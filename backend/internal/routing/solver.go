package routing

import (
	"context"
	"slices"
	"sort"
)

// Solver é o motor de cálculo. Deve respeitar o prazo do ctx.
type Solver interface {
	Solve(ctx context.Context, p Problem) (Solution, error)
}

// Heuristic encaixa cada entrega na posição mais barata e depois melhora trocando
// posições. É determinística, não promete o ótimo e serve de referência para o OR-Tools.
type Heuristic struct{}

const (
	heuristicName    = "go-insertion-relocate"
	heuristicVersion = "1"
)

type search struct {
	p      *Problem
	routes [][]int
	costs  []int64
}

func (s *search) total() int64 {
	var t int64
	for _, c := range s.costs {
		t += c
	}
	return t
}

// best acha a inserção mais barata do job; courier -1 = nenhuma possível.
func (s *search) best(job int) (courier, pos int, seqCost int64) {
	courier = -1
	var bestDelta int64
	for c := range s.routes {
		if !s.allowed(job, c) {
			continue
		}
		if len(s.routes[c]) >= s.p.Couriers[c].MaxStops {
			continue
		}
		for at := 0; at <= len(s.routes[c]); at++ {
			_, cost, ok := evaluate(s.p, c, slices.Insert(slices.Clone(s.routes[c]), at, job))
			if !ok {
				continue
			}
			if d := cost - s.costs[c]; courier < 0 || d < bestDelta {
				courier, pos, seqCost, bestDelta = c, at, cost, d
			}
		}
	}
	return courier, pos, seqCost
}

func (s *search) insert(job, c, pos int, cost int64) {
	s.routes[c] = slices.Insert(slices.Clone(s.routes[c]), pos, job)
	s.costs[c] = cost
}

// relocate tira um job e o recoloca onde ficar mais barato. Devolve se melhorou.
func (s *search) relocate(c, at int) bool {
	job, before := s.routes[c][at], s.total()
	oldR, oldC := slices.Clone(s.routes), slices.Clone(s.costs)
	s.routes[c] = slices.Delete(slices.Clone(s.routes[c]), at, at+1)
	_, cost, ok := evaluate(s.p, c, s.routes[c])
	if ok {
		s.costs[c] = cost
		if nc, pos, ncost := s.best(job); nc >= 0 {
			s.insert(job, nc, pos, ncost)
			if s.total() < before {
				return true
			}
		}
	}
	s.routes, s.costs = oldR, oldC
	return false
}

// reverse inverte um trecho da rota (2-opt). Devolve se melhorou.
func (s *search) reverse(c, i, j int) bool {
	seq := slices.Clone(s.routes[c])
	slices.Reverse(seq[i : j+1])
	_, cost, ok := evaluate(s.p, c, seq)
	if !ok || cost >= s.costs[c] {
		return false
	}
	s.routes[c], s.costs[c] = seq, cost
	return true
}

// improve tenta uma melhora; done=true quando não há mais nenhuma ou o prazo acabou.
func (s *search) improve(ctx context.Context) (done bool) {
	for c := range s.routes {
		for i := range s.routes[c] {
			if ctx.Err() != nil {
				return true
			}
			if s.relocate(c, i) {
				return false
			}
			for j := i + 1; j < len(s.routes[c]); j++ {
				if s.reverse(c, i, j) {
					return false
				}
			}
		}
	}
	return true
}

// insertionOrder: as já atribuídas primeiro (ocupam vaga certa); depois por prioridade,
// na ordem de chegada do pedido.
func insertionOrder(p *Problem) []int {
	order := make([]int, len(p.Jobs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		x, y := p.Jobs[order[a]], p.Jobs[order[b]]
		if (x.FixedCourierID != "") != (y.FixedCourierID != "") {
			return x.FixedCourierID != ""
		}
		return x.Priority > y.Priority
	})
	return order
}

func (Heuristic) Solve(ctx context.Context, p Problem) (Solution, error) {
	out := Solution{ContractVersion: ContractVersion, RunID: p.RunID, Status: SolverFeasible,
		Engine: heuristicName, EngineVersion: heuristicVersion, Routes: []Route{}, Unallocated: []Unallocated{}}
	s := &search{p: &p, routes: make([][]int, len(p.Couriers)), costs: make([]int64, len(p.Couriers))}

	var left []int
	for _, j := range insertionOrder(&p) {
		if ctx.Err() != nil {
			out.Status = SolverTimeout
			return out, nil
		}
		if c, pos, cost := s.best(j); c >= 0 {
			s.insert(j, c, pos, cost)
		} else {
			left = append(left, j)
		}
	}
	out.Metrics.BaselineCost = s.total()
	for !s.improve(ctx) {
	}
	out.Metrics.TimeLimitHit = ctx.Err() != nil
	out.Metrics.Cost = s.total()

	for c, seq := range s.routes {
		if len(seq) > 0 {
			r, _, _ := evaluate(&p, c, seq)
			out.Routes = append(out.Routes, r)
		}
	}
	for _, j := range left {
		out.Unallocated = append(out.Unallocated, Unallocated{p.Jobs[j].DeliveryID, s.whyLeft(j)})
		out.Status = SolverPartial
	}
	return out, nil
}

// allowed: entrega atribuída só com o seu entregador; pedido novo só com quem não está na rua.
func (s *search) allowed(job, c int) bool {
	if f := s.p.Jobs[job].FixedCourierID; f != "" {
		return f == s.p.Couriers[c].ID
	}
	return !s.p.Couriers[c].OnRoute
}

// whyLeft: se algum entregador possível tem vaga, o que faltou foi caminho.
func (s *search) whyLeft(job int) string {
	for c := range s.routes {
		if s.allowed(job, c) && len(s.routes[c]) < s.p.Couriers[c].MaxStops {
			return ReasonNoPath
		}
	}
	return ReasonNoCapacity
}
