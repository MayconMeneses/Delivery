package routing

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/delivery/backend/internal/platform/apperr"
)

func problemWith(couriers, jobs, maxStops int, seed int64) Problem {
	r := rand.New(rand.NewSource(seed))
	p := Problem{ContractVersion: ContractVersion, RunID: "run", Origin: Point{-4.40, -40.90},
		Params: Params{ServiceS: 180, CourierUseS: 300}}
	for i := range couriers {
		p.Couriers = append(p.Couriers, Courier{ID: fmt.Sprintf("c%d", i), Profile: "motorcycle", MaxStops: maxStops})
	}
	for i := range jobs {
		p.Jobs = append(p.Jobs, Job{DeliveryID: fmt.Sprintf("d%d", i), Location: Point{-4.40 + r.Float64()*0.05, -40.90 + r.Float64()*0.05}})
	}
	fill(&p)
	return p
}

func fill(p *Problem) {
	pts, profiles := []Point{p.Origin}, []string{}
	for _, j := range p.Jobs {
		pts = append(pts, j.Location)
	}
	pts = append(pts, p.Starts...)
	for _, c := range p.Couriers {
		profiles = append(profiles, c.Profile)
	}
	p.Matrix, _ = StraightLine{}.Build(context.Background(), pts, profiles)
}

func mustSolve(t *testing.T, p Problem) Solution {
	t.Helper()
	s, err := Heuristic{}.Solve(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(CheckStructure(&p, &s), CheckNumbers(&p, &s)); err != nil {
		t.Fatalf("solução inválida: %v", err)
	}
	return s
}

func TestStraightLineMatrix(t *testing.T) {
	m, _ := StraightLine{}.Build(context.Background(), []Point{{0, 0}, {1, 0}}, []string{"motorcycle", "on_foot"})
	// Um grau de latitude ≈ 111,195 km; com o fator 1,4 ≈ 155,673 km.
	if d := m.DistanceM[0][1]; d < 155_600 || d > 155_750 {
		t.Fatalf("distância %d m", d)
	}
	if m.DistanceM[0][0] != 0 || m.DurationS["on_foot"][0][1] <= m.DurationS["motorcycle"][0][1] {
		t.Fatal("matriz incoerente")
	}
	if m.Method != MethodStraightLine {
		t.Fatal("estimativa sem identificação")
	}
}

func permute(a []int, k int, fn func([]int)) {
	if k == len(a) {
		fn(a)
		return
	}
	for i := k; i < len(a); i++ {
		a[k], a[i] = a[i], a[k]
		permute(a, k+1, fn)
		a[k], a[i] = a[i], a[k]
	}
}

// Compara com o ótimo por força bruta e com a referência simples.
func TestHeuristicAgainstOptimum(t *testing.T) {
	worst := 1.0
	for seed := int64(1); seed <= 30; seed++ {
		p := problemWith(1, 7, 20, seed)
		s := mustSolve(t, p)
		if s.Metrics.Cost > s.Metrics.BaselineCost {
			t.Fatalf("semente %d: pior que a referência simples", seed)
		}
		optimum := int64(-1)
		permute([]int{0, 1, 2, 3, 4, 5, 6}, 0, func(seq []int) {
			if _, c, _ := evaluate(&p, 0, seq); optimum < 0 || c < optimum {
				optimum = c
			}
		})
		if s.Metrics.Cost < optimum {
			t.Fatalf("semente %d: custo abaixo do ótimo, conta errada", seed)
		}
		worst = max(worst, float64(s.Metrics.Cost)/float64(optimum))
	}
	t.Logf("pior caso: %.1f%% acima do ótimo", (worst-1)*100)
	if worst > 1.15 {
		t.Fatalf("pior caso %.2f vezes o ótimo", worst)
	}
}

func TestHeuristicRespectsLimits(t *testing.T) {
	t.Run("capacidade: o que não cabe aparece com motivo", func(t *testing.T) {
		s := mustSolve(t, problemWith(2, 7, 3, 1))
		if s.Status != SolverPartial || len(s.Unallocated) != 1 || s.Unallocated[0].Reason != ReasonNoCapacity {
			t.Fatalf("%s %+v", s.Status, s.Unallocated)
		}
	})
	t.Run("entrega atribuída não troca de entregador", func(t *testing.T) {
		p := problemWith(3, 6, 5, 2)
		p.Jobs[4].FixedCourierID = "c2"
		for _, r := range mustSolve(t, p).Routes {
			for _, st := range r.Stops {
				if st.DeliveryID == "d4" && r.CourierID != "c2" {
					t.Fatal("trocou de entregador")
				}
			}
		}
	})
	t.Run("prioridade vai antes quando o resto é igual", func(t *testing.T) {
		p := problemWith(1, 2, 5, 3)
		p.Jobs[0].Location, p.Jobs[1].Location = Point{-4.41, -40.90}, Point{-4.39, -40.90}
		p.Jobs[1].Priority = 2
		fill(&p)
		if s := mustSolve(t, p); s.Routes[0].Stops[0].DeliveryID != "d1" {
			t.Fatal("prioridade ignorada")
		}
	})
	t.Run("trecho inacessível e dado ausente não viram zero", func(t *testing.T) {
		for _, v := range []int64{Unreachable, Missing} {
			p := problemWith(1, 2, 5, 4)
			for i := range p.Matrix.DistanceM {
				p.Matrix.DistanceM[i][2] = v
			}
			s := mustSolve(t, p)
			if s.Status != SolverPartial || s.Unallocated[0] != (Unallocated{"d1", ReasonNoPath}) {
				t.Fatalf("%d: %+v", v, s.Unallocated)
			}
		}
	})
	t.Run("retorno à origem entra na distância", func(t *testing.T) {
		p := problemWith(1, 1, 5, 5)
		oneWay := mustSolve(t, p).Routes[0].DistanceM
		p.Params.ReturnToOrigin = true
		if got := mustSolve(t, p).Routes[0].DistanceM; got != 2*oneWay {
			t.Fatalf("%d, esperava %d", got, 2*oneWay)
		}
	})
	t.Run("determinístico", func(t *testing.T) {
		p := problemWith(3, 15, 8, 6)
		if a, b := fmt.Sprint(mustSolve(t, p)), fmt.Sprint(mustSolve(t, p)); a != b {
			t.Fatal("duas execuções deram resultados diferentes")
		}
	})
}

// Uma solução adulterada não pode passar, venha de que motor vier.
func TestChecksRejectBadSolutions(t *testing.T) {
	p := problemWith(2, 4, 4, 7)
	p.Jobs[0].FixedCourierID = "c0"
	route := func(s *Solution) *Route {
		for i := range s.Routes {
			if s.Routes[i].CourierID == "c0" {
				return &s.Routes[i]
			}
		}
		t.Fatal("rota de c0 ausente")
		return nil
	}
	other := func(id string) func(*Solution) {
		return func(s *Solution) {
			s.Routes = []Route{*route(s)}
			s.Routes[0].CourierID = id
			for _, j := range p.Jobs {
				in := false
				for _, st := range s.Routes[0].Stops {
					in = in || st.DeliveryID == j.DeliveryID
				}
				if !in {
					s.Unallocated = append(s.Unallocated, Unallocated{j.DeliveryID, ReasonNoCapacity})
					s.Status = SolverPartial
				}
			}
		}
	}
	cases := map[string]func(*Solution){
		"entrega repetida":         func(s *Solution) { r := route(s); r.Stops = append(r.Stops, r.Stops[0]) },
		"entrega faltando":         func(s *Solution) { r := route(s); r.Stops = r.Stops[:len(r.Stops)-1] },
		"entrega de fora":          func(s *Solution) { route(s).Stops[0].DeliveryID = "intrusa" },
		"entregador desconhecido":  other("c9"),
		"troca de custódia":        other("c1"),
		"distância mentirosa":      func(s *Solution) { route(s).DistanceM++ },
		"horário mentiroso":        func(s *Solution) { route(s).Stops[0].ArrivalS-- },
		"situação mentirosa":       func(s *Solution) { s.Status = SolverPartial },
		"outra execução":           func(s *Solution) { s.RunID = "x" },
		"outra versão de contrato": func(s *Solution) { s.ContractVersion = "routing.v0" },
		"fora da rota sem motivo": func(s *Solution) {
			other("c0")(s)
			s.Status = SolverPartial
			s.Unallocated = append(s.Unallocated, Unallocated{"d0", ""})
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			s := mustSolve(t, p)
			spoil(&s)
			if CheckStructure(&p, &s) == nil && CheckNumbers(&p, &s) == nil {
				t.Fatal("aceitou solução adulterada")
			}
		})
	}
	t.Run("capacidade estourada", func(t *testing.T) {
		s, q := mustSolve(t, p), p
		q.Couriers = []Courier{{ID: "c0", Profile: "motorcycle"}, {ID: "c1", Profile: "motorcycle"}}
		if CheckStructure(&q, &s) == nil {
			t.Fatal("aceitou")
		}
	})
}

type fakeSolver func(context.Context, Problem) (Solution, error)

func (f fakeSolver) Solve(ctx context.Context, p Problem) (Solution, error) { return f(ctx, p) }

// Cenário crítico 9: prazo esgotado não é inviabilidade, e falha não vira sucesso.
func TestPlannerDistinguishesOutcomes(t *testing.T) {
	cases := []struct {
		name, want string
		solver     fakeSolver
	}{
		{"prazo esgotado", SolverTimeout, func(ctx context.Context, _ Problem) (Solution, error) {
			<-ctx.Done()
			return Solution{}, ctx.Err()
		}},
		{"falha do motor", SolverFailed, func(context.Context, Problem) (Solution, error) { return Solution{}, errors.New("falha") }},
		{"solução inválida", SolverInvalid, func(context.Context, Problem) (Solution, error) { return Solution{Status: SolverFeasible}, nil }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pl := NewPlanner()
			pl.Solver, pl.Budget = c.solver, 20*time.Millisecond
			p := problemWith(1, 2, 5, 1)
			s, err := pl.Run(context.Background(), "t", &p)
			if err != nil || s.Status != c.want || len(s.Routes) != 0 || len(s.Unallocated) != 2 {
				t.Fatalf("%v %+v", err, s)
			}
		})
	}
	t.Run("motor próprio com prazo já esgotado", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if s, _ := (Heuristic{}).Solve(ctx, problemWith(1, 2, 5, 1)); s.Status != SolverTimeout {
			t.Fatal(s.Status)
		}
	})
	t.Run("sem entregador e sem entrega", func(t *testing.T) {
		pl := NewPlanner()
		a, b := problemWith(0, 2, 5, 1), problemWith(1, 0, 5, 1)
		sa, _ := pl.Run(context.Background(), "t", &a)
		sb, _ := pl.Run(context.Background(), "t", &b)
		if sa.Status != SolverNoCourier || sb.Status != SolverNothing {
			t.Fatal(sa.Status, sb.Status)
		}
	})
}

func TestPlannerOneRunPerTenant(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	pl := NewPlanner()
	pl.Solver = fakeSolver(func(ctx context.Context, p Problem) (Solution, error) {
		close(started)
		<-release
		return Heuristic{}.Solve(ctx, p)
	})
	done := make(chan Solution)
	go func() {
		p := problemWith(1, 2, 5, 1)
		s, _ := pl.Run(context.Background(), "a", &p)
		done <- s
	}()
	<-started
	p := problemWith(1, 2, 5, 1)
	if _, err := pl.Run(context.Background(), "a", &p); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("segundo cálculo do mesmo estabelecimento: %v", err)
	}
	close(release)
	if s := <-done; s.Status != SolverFeasible {
		t.Fatal(s.Status)
	}
	pl.Solver = Heuristic{}
	if s, err := pl.Run(context.Background(), "a", &p); err != nil || s.Status != SolverFeasible {
		t.Fatalf("não liberou depois: %v", err)
	}
}

// Nenhum estabelecimento monopoliza o motor: além de um cálculo por estabelecimento,
// há um teto global; quem chega com o teto cheio é recusado, e a vaga volta ao terminar.
func TestPlannerGlobalLimit(t *testing.T) {
	var started sync.WaitGroup
	release := make(chan struct{})
	pl := NewPlanner()
	pl.Solver = fakeSolver(func(ctx context.Context, p Problem) (Solution, error) {
		started.Done()
		<-release
		return Heuristic{}.Solve(ctx, p)
	})
	var done sync.WaitGroup
	started.Add(maxParallel)
	done.Add(maxParallel)
	for i := range maxParallel {
		go func() {
			defer done.Done()
			p := problemWith(1, 2, 5, 1)
			if _, err := pl.Run(context.Background(), fmt.Sprintf("t%d", i), &p); err != nil {
				t.Errorf("cálculo %d: %v", i, err)
			}
		}()
	}
	started.Wait()
	p := problemWith(1, 2, 5, 1)
	if _, err := pl.Run(context.Background(), "outro", &p); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("passou do teto global: %v", err)
	}
	close(release)
	done.Wait()
	pl.Solver = Heuristic{}
	if _, err := pl.Run(context.Background(), "outro", &p); err != nil {
		t.Fatalf("a vaga não voltou: %v", err)
	}
}

// No tamanho máximo, termina dentro do orçamento e com solução válida.
func TestHeuristicMaxSizeWithinBudget(t *testing.T) {
	pl := NewPlanner()
	p := problemWith(maxCouriers, maxJobs, defaultStops, 9)
	start := time.Now()
	s, err := pl.Run(context.Background(), "t", &p)
	if err != nil || s.Status != SolverFeasible {
		t.Fatalf("%v %s", err, s.Status)
	}
	if e := time.Since(start); e > pl.Budget+time.Second {
		t.Fatalf("levou %v", e)
	}
	t.Logf("%d entregas, %d entregadores: %d ms, prazo atingido: %v, custo %d (referência %d)",
		maxJobs, maxCouriers, s.Metrics.ElapsedMS, s.Metrics.TimeLimitHit, s.Metrics.Cost, s.Metrics.BaselineCost)
}
