package routing

import (
	"context"
	"errors"
	"testing"
)

// onRoute põe o entregador c na rua, partindo de start e levando os jobs indicados.
func onRoute(p *Problem, c int, start Point, carried ...int) {
	cr := &p.Couriers[c]
	cr.OnRoute, cr.Start, cr.MaxStops = true, StartLastDelivered, len(carried)
	cr.StartNode = 1 + len(p.Jobs) + len(p.Starts)
	p.Starts = append(p.Starts, start)
	for _, j := range carried {
		p.Jobs[j].FixedCourierID, p.Jobs[j].Carried = cr.ID, true
	}
	fill(p)
}

func TestHeuristicOnRouteStartsFromOwnPoint(t *testing.T) {
	for seed := int64(1); seed <= 6; seed++ {
		p := problemWith(2, 7, 5, seed)
		onRoute(&p, 0, Point{-4.38, -40.88}, 0, 1, 2, 3)
		s := mustSolve(t, p)
		var r Route
		for _, x := range s.Routes {
			if x.CourierID == "c0" {
				r = x
			}
		}
		if len(r.Stops) != 4 {
			t.Fatalf("semente %d: rota de quem está na rua %+v", seed, r)
		}
		idx := map[string]int{}
		for i, j := range p.Jobs {
			idx[j.DeliveryID] = i
		}
		if first := idx[r.Stops[0].DeliveryID]; r.Stops[0].LegM != p.Matrix.DistanceM[p.Couriers[0].StartNode][first+1] {
			t.Errorf("semente %d: o primeiro trecho não parte do ponto do entregador", seed)
		}
		// Melhor ordem possível, partindo do ponto dele e sem a penalidade de acionamento.
		best := int64(-1)
		permute([]int{0, 1, 2, 3}, 0, func(seq []int) {
			if _, c, ok := evaluate(&p, 0, seq); ok && (best < 0 || c < best) {
				best = c
			}
		})
		_, got, _ := evaluate(&p, 0, []int{idx[r.Stops[0].DeliveryID], idx[r.Stops[1].DeliveryID], idx[r.Stops[2].DeliveryID], idx[r.Stops[3].DeliveryID]})
		var arrivals int64
		for _, st := range r.Stops {
			arrivals += st.ArrivalS
		}
		if got != arrivals || got < best || float64(got) > 1.05*float64(best) {
			t.Errorf("semente %d: custo %d, soma das chegadas %d, melhor %d", seed, got, arrivals, best)
		}
	}
}

func TestChecksRejectBadProblems(t *testing.T) {
	cases := map[string]func(p *Problem){
		"partida fora da matriz":     func(p *Problem) { p.Couriers[0].StartNode = 99 },
		"partida numa entrega":       func(p *Problem) { p.Couriers[0].StartNode = 1 },
		"partida sem estar na rua":   func(p *Problem) { p.Couriers[0].OnRoute = false },
		"partida repetida":           func(p *Problem) { p.Couriers[1].OnRoute, p.Couriers[1].StartNode = true, p.Couriers[0].StartNode },
		"partida sem dono":           func(p *Problem) { p.Starts = append(p.Starts, Point{}) },
		"coletada sem quem a leva":   func(p *Problem) { p.Jobs[4].Carried = true },
		"coletada com quem não está": func(p *Problem) { p.Jobs[0].FixedCourierID = "c1" },
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			p := problemWith(2, 5, 5, 3)
			onRoute(&p, 0, Point{-4.38, -40.88}, 0, 1)
			s := mustSolve(t, p)
			spoil(&p)
			if CheckStructure(&p, &s) == nil {
				t.Fatal("aceitou retrato incoerente")
			}
		})
	}
	t.Run("pedido novo para quem está na rua", func(t *testing.T) {
		p := problemWith(2, 5, 5, 3)
		onRoute(&p, 0, Point{-4.38, -40.88}, 0)
		s := mustSolve(t, p)
		for i := range s.Routes {
			if s.Routes[i].CourierID == "c0" {
				s.Routes[i].Stops = append(s.Routes[i].Stops, Stop{DeliveryID: "d4"})
			}
		}
		s.Unallocated = nil
		for i := range s.Routes {
			if s.Routes[i].CourierID == "c1" {
				var keep []Stop
				for _, st := range s.Routes[i].Stops {
					if st.DeliveryID != "d4" {
						keep = append(keep, st)
					}
				}
				s.Routes[i].Stops = keep
			}
		}
		p.Couriers[0].MaxStops = 5
		if err := CheckStructure(&p, &s); err == nil {
			t.Fatal("aceitou pedido novo para quem está na rua")
		}
	})
	t.Run("matriz sem os pontos de partida", func(t *testing.T) {
		p := problemWith(2, 5, 5, 3)
		onRoute(&p, 0, Point{-4.38, -40.88}, 0)
		s := mustSolve(t, p)
		p.Starts = nil
		p.Couriers[0].StartNode = 0
		p.Couriers[0].OnRoute = false
		if CheckNumbers(&p, &s) == nil {
			t.Fatal("aceitou matriz de tamanho errado")
		}
	})
}

func TestRealEngineOnRoute(t *testing.T) {
	r := realService(t)
	for seed := int64(1); seed <= 4; seed++ {
		p := problemWith(4, 18, 5, seed)
		onRoute(&p, 0, Point{-4.38, -40.88}, 0, 1, 2)
		onRoute(&p, 1, Point{-4.42, -40.86}, 3)
		p.Params.ReturnToOrigin = seed%2 == 0
		ctx, cancel := context.WithTimeout(context.Background(), defaultBudget)
		s, err := r.Solve(ctx, p)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(CheckStructure(&p, &s), CheckNumbers(&p, &s)); err != nil {
			t.Fatalf("semente %d: %v", seed, err)
		}
		for _, u := range s.Unallocated {
			if u.DeliveryID == "d0" || u.DeliveryID == "d1" || u.DeliveryID == "d2" || u.DeliveryID == "d3" {
				t.Errorf("semente %d: entrega coletada ficou fora da rota: %+v", seed, u)
			}
		}
		v, _ := score(&p, &s)
		ref := mustSolve(t, p)
		if rv, _ := score(&p, &ref); rv.less(v) {
			t.Logf("semente %d: OR-Tools pior que a referência (%+v contra %+v)", seed, v, rv)
		}
	}
}
