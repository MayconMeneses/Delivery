package routing

import "fmt"

// evaluate percorre a sequência de jobs do entregador. ok=false se algum trecho é
// inacessível ou não tem dado. Usado pelo motor e, de novo, pela validação.
//
// Custo = soma da chegada de cada parada × (1 + prioridade) + penalidade de acionamento
// (+ o retorno, quando configurado). Menor espera somada do cliente, sem acionar gente à toa.
// Quem já está na rua parte do próprio ponto (StartNode) e não paga o acionamento.
func evaluate(p *Problem, courier int, seq []int) (r Route, cost int64, ok bool) {
	c := p.Couriers[courier]
	r = Route{CourierID: c.ID, Stops: make([]Stop, 0, len(seq))}
	if len(seq) == 0 {
		return r, 0, true
	}
	dur, has := p.Matrix.DurationS[c.Profile]
	if !has {
		return r, 0, false
	}
	node, now := c.StartNode, int64(0)
	if !c.OnRoute {
		cost = p.Params.CourierUseS
	}
	for _, j := range seq {
		d, t := p.Matrix.DistanceM[node][j+1], dur[node][j+1]
		if d < 0 || t < 0 {
			return r, 0, false
		}
		now += t
		r.DistanceM += d
		r.Stops = append(r.Stops, Stop{DeliveryID: p.Jobs[j].DeliveryID, LegM: d, ArrivalS: now})
		cost += now * (1 + p.Jobs[j].Priority)
		now += p.Params.ServiceS
		node = j + 1
	}
	if p.Params.ReturnToOrigin {
		d, t := p.Matrix.DistanceM[node][0], dur[node][0]
		if d < 0 || t < 0 {
			return r, 0, false
		}
		now += t
		r.DistanceM += d
		cost += t
	}
	r.DurationS = now
	return r, cost, true
}

// CheckStructure confere cobertura, unicidade, capacidade e custódia da solução.
func CheckStructure(p *Problem, s *Solution) error {
	if s.ContractVersion != ContractVersion || p.ContractVersion != ContractVersion {
		return fmt.Errorf("versão de contrato desconhecida")
	}
	if s.RunID != p.RunID {
		return fmt.Errorf("solução de outra execução")
	}
	if err := checkProblem(p); err != nil {
		return err
	}
	jobs := map[string]Job{}
	for _, j := range p.Jobs {
		jobs[j.DeliveryID] = j
	}
	couriers := map[string]Courier{}
	for _, c := range p.Couriers {
		couriers[c.ID] = c
	}
	seen := map[string]bool{}
	mark := func(id string) error {
		if _, known := jobs[id]; !known {
			return fmt.Errorf("entrega %s não faz parte do pedido de cálculo", id)
		}
		if seen[id] {
			return fmt.Errorf("entrega %s repetida", id)
		}
		seen[id] = true
		return nil
	}
	used := map[string]bool{}
	for _, r := range s.Routes {
		c, known := couriers[r.CourierID]
		if !known || used[r.CourierID] {
			return fmt.Errorf("entregador %s desconhecido ou repetido", r.CourierID)
		}
		used[r.CourierID] = true
		if len(r.Stops) == 0 || len(r.Stops) > c.MaxStops {
			return fmt.Errorf("entregador %s com %d paradas (limite %d)", c.ID, len(r.Stops), c.MaxStops)
		}
		for _, st := range r.Stops {
			if err := mark(st.DeliveryID); err != nil {
				return err
			}
			j := jobs[st.DeliveryID]
			if f := j.FixedCourierID; f != "" && f != c.ID {
				return fmt.Errorf("entrega %s não pode trocar de entregador", st.DeliveryID)
			}
			if c.OnRoute && j.FixedCourierID != c.ID {
				return fmt.Errorf("entregador %s está na rua e não pode receber entrega nova", c.ID)
			}
		}
	}
	for _, u := range s.Unallocated {
		if err := mark(u.DeliveryID); err != nil {
			return err
		}
		if u.Reason == "" {
			return fmt.Errorf("entrega %s fora da rota sem motivo", u.DeliveryID)
		}
	}
	if len(seen) != len(p.Jobs) {
		return fmt.Errorf("a solução cobre %d de %d entregas", len(seen), len(p.Jobs))
	}
	want := SolverFeasible
	if len(s.Unallocated) > 0 {
		want = SolverPartial
	}
	if s.Status != want {
		return fmt.Errorf("situação %s não corresponde ao conteúdo (%s)", s.Status, want)
	}
	return nil
}

// square: matriz n × n.
func square[T any](m [][]T, n int) bool {
	if len(m) != n {
		return false
	}
	for _, row := range m {
		if len(row) != n {
			return false
		}
	}
	return true
}

// checkProblem confere o retrato: pontos de partida na matriz e custódia coerente.
func checkProblem(p *Problem) error {
	first, n := 1+len(p.Jobs), 1+len(p.Jobs)+len(p.Starts)
	onRoute, used := map[string]bool{}, map[int]bool{}
	for _, c := range p.Couriers {
		if c.StartNode != 0 {
			if used[c.StartNode] {
				return fmt.Errorf("ponto de partida repetido")
			}
			used[c.StartNode] = true
		}
		switch {
		case c.StartNode != 0 && (c.StartNode < first || c.StartNode >= n):
			return fmt.Errorf("entregador %s com ponto de partida fora da matriz", c.ID)
		case c.StartNode != 0 && !c.OnRoute:
			return fmt.Errorf("entregador %s fora da rua com ponto de partida próprio", c.ID)
		}
		onRoute[c.ID] = c.OnRoute
	}
	if len(used) != len(p.Starts) {
		return fmt.Errorf("ponto de partida sem entregador")
	}
	for _, j := range p.Jobs {
		if j.Carried && !onRoute[j.FixedCourierID] {
			return fmt.Errorf("entrega coletada %s sem o entregador que a leva", j.DeliveryID)
		}
	}
	return nil
}

// CheckNumbers refaz as contas de distância e tempo com a matriz usada.
// Pressupõe uma solução já aprovada por CheckStructure.
func CheckNumbers(p *Problem, s *Solution) error {
	n := 1 + len(p.Jobs) + len(p.Starts)
	if !square(p.Matrix.DistanceM, n) {
		return fmt.Errorf("matriz de distâncias fora do tamanho (%d nós)", n)
	}
	for profile, m := range p.Matrix.DurationS {
		if !square(m, n) {
			return fmt.Errorf("matriz de tempos de %s fora do tamanho (%d nós)", profile, n)
		}
	}
	idx, cidx := map[string]int{}, map[string]int{}
	for i, j := range p.Jobs {
		idx[j.DeliveryID] = i
	}
	for i, c := range p.Couriers {
		cidx[c.ID] = i
	}
	for _, r := range s.Routes {
		seq := make([]int, 0, len(r.Stops))
		for _, st := range r.Stops {
			seq = append(seq, idx[st.DeliveryID])
		}
		got, _, ok := evaluate(p, cidx[r.CourierID], seq)
		if !ok {
			return fmt.Errorf("rota de %s usa trecho inacessível ou sem dado", r.CourierID)
		}
		if got.DistanceM != r.DistanceM || got.DurationS != r.DurationS {
			return fmt.Errorf("rota de %s com distância ou tempo divergente", r.CourierID)
		}
		for i := range got.Stops {
			if got.Stops[i] != r.Stops[i] {
				return fmt.Errorf("parada %d de %s divergente", i+1, r.CourierID)
			}
		}
	}
	return nil
}
