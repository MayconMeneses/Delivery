package routing

import (
	"context"
	"sync"
	"time"

	"github.com/delivery/backend/internal/platform/apperr"
)

// Limites provisórios (H-06: até ~200 pedidos/dia e ~20 entregadores por estabelecimento).
const (
	maxJobs       = 200
	maxCouriers   = 50
	defaultStops  = 5
	maxStops      = 20
	defaultBudget = 2 * time.Second
	maxParallel   = 4
)

// Planner executa o cálculo com orçamento de tempo, um por estabelecimento de cada vez.
type Planner struct {
	Matrix MatrixProvider
	Solver Solver
	Budget time.Duration

	slots   chan struct{}
	running sync.Map
}

func NewPlanner() *Planner {
	return &Planner{Matrix: StraightLine{}, Solver: Heuristic{}, Budget: defaultBudget, slots: make(chan struct{}, maxParallel)}
}

// Run devolve sempre uma solução com situação explícita; falha do motor não vira erro
// genérico. Só devolve erro quando o limite de cálculos simultâneos foi atingido.
func (pl *Planner) Run(ctx context.Context, tenantID string, p *Problem) (Solution, error) {
	if _, busy := pl.running.LoadOrStore(tenantID, true); busy {
		return Solution{}, apperr.New(apperr.ErrConflict, "já há um cálculo de rotas em andamento")
	}
	defer pl.running.Delete(tenantID)
	select {
	case pl.slots <- struct{}{}:
		defer func() { <-pl.slots }()
	default:
		return Solution{}, apperr.New(apperr.ErrConflict, "muitos cálculos de rota agora; tente em instantes")
	}

	start := time.Now()
	p.Params.BudgetMS = pl.Budget.Milliseconds()
	s := pl.solve(ctx, p)
	s.Metrics.ElapsedMS = time.Since(start).Milliseconds()
	return s, nil
}

func (pl *Planner) solve(ctx context.Context, p *Problem) Solution {
	switch {
	case len(p.Jobs) == 0:
		return noSolution(p, SolverNothing, "")
	case len(p.Couriers) == 0:
		return noSolution(p, SolverNoCourier, ReasonNoCourier)
	case checkProblem(p) != nil:
		return noSolution(p, SolverInvalid, ReasonNotCalculated)
	}
	ctx, cancel := context.WithTimeout(ctx, pl.Budget)
	defer cancel()

	pts := []Point{p.Origin}
	for _, j := range p.Jobs {
		pts = append(pts, j.Location)
	}
	pts = append(pts, p.Starts...)
	profiles := []string{}
	for _, c := range p.Couriers {
		profiles = append(profiles, c.Profile)
	}
	m, err := pl.Matrix.Build(ctx, pts, profiles)
	if err != nil {
		return noSolution(p, SolverFailed, ReasonNotCalculated)
	}
	p.Matrix = m
	s, err := pl.Solver.Solve(ctx, *p)
	switch {
	case err != nil && ctx.Err() != nil, err == nil && s.Status == SolverTimeout:
		return noSolution(p, SolverTimeout, ReasonNotCalculated)
	case err != nil:
		return noSolution(p, SolverFailed, ReasonNotCalculated)
	}
	if CheckStructure(p, &s) != nil || CheckNumbers(p, &s) != nil {
		return noSolution(p, SolverInvalid, ReasonNotCalculated)
	}
	return s
}

func noSolution(p *Problem, status, reason string) Solution {
	s := Solution{ContractVersion: ContractVersion, RunID: p.RunID, Status: status, Engine: "none", EngineVersion: "0",
		Routes: []Route{}, Unallocated: []Unallocated{}}
	for _, j := range p.Jobs {
		s.Unallocated = append(s.Unallocated, Unallocated{j.DeliveryID, reason})
	}
	return s
}
