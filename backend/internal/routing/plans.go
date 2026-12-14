package routing

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

// Plan é a visão da proposta para a tela.
type Plan struct {
	ID             string        `json:"id"`
	Status         string        `json:"status"`
	SolverStatus   string        `json:"solver_status"`
	Engine         string        `json:"engine"`
	EngineVersion  string        `json:"engine_version"`
	EstimateMethod string        `json:"estimate_method"`
	Origin         Point         `json:"origin"`
	Params         Params        `json:"params"`
	Routes         []Route       `json:"routes"`
	Unallocated    []Unallocated `json:"unallocated"`
	Metrics        Metrics       `json:"metrics"`
	CreatedAt      time.Time     `json:"created_at"`
	AppliedAt      *time.Time    `json:"applied_at"`
}

type stored struct {
	status    string
	problem   Problem
	solution  Solution
	createdAt time.Time
	appliedAt *time.Time
}

func (s stored) view() Plan {
	couriers := map[string]Courier{}
	for _, c := range s.problem.Couriers {
		couriers[c.ID] = c
	}
	routes := make([]Route, 0, len(s.solution.Routes))
	for _, r := range s.solution.Routes {
		if c := couriers[r.CourierID]; c.OnRoute {
			r.Start = c.Start
			for _, f := range c.Frozen {
				r.Frozen = append(r.Frozen, f.DeliveryID)
			}
		}
		routes = append(routes, r)
	}
	return Plan{ID: s.problem.RunID, Status: s.status, SolverStatus: s.solution.Status,
		Engine: s.solution.Engine, EngineVersion: s.solution.EngineVersion, EstimateMethod: s.problem.Matrix.Method,
		Origin: s.problem.Origin, Params: s.problem.Params, Routes: routes,
		Unallocated: append(append([]Unallocated{}, s.solution.Unallocated...), s.problem.Excluded...),
		Metrics:     s.solution.Metrics, CreatedAt: s.createdAt, AppliedAt: s.appliedAt}
}

// Store grava a proposta. A matriz não é guardada: só o método usado.
func Store(ctx context.Context, tx pgx.Tx, actor string, p Problem, sol Solution) (Plan, error) {
	p.Matrix = Matrix{Method: p.Matrix.Method}
	input, err := json.Marshal(p)
	if err != nil {
		return Plan{}, err
	}
	solution, err := json.Marshal(sol)
	if err != nil {
		return Plan{}, err
	}
	st := stored{status: "failed", problem: p, solution: sol}
	if len(sol.Routes) > 0 {
		st.status = "proposed"
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO app.route_plans (id, status, solver_status, contract_version, engine, engine_version, input, solution, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING created_at`,
		p.RunID, st.status, sol.Status, ContractVersion, sol.Engine, sol.EngineVersion, input, solution, actor).Scan(&st.createdAt)
	if err != nil {
		return Plan{}, apperr.FromDB(err)
	}
	return st.view(), audit.Record(ctx, tx, actor, "route_plan.created", "route_plan", p.RunID, nil,
		map[string]any{"solver_status": sol.Status, "routes": len(sol.Routes), "unallocated": len(sol.Unallocated) + len(p.Excluded)})
}

// load lê a proposta; lock é "" ou "FOR UPDATE".
func load(ctx context.Context, tx pgx.Tx, id, lock string) (stored, error) {
	var s stored
	var input, solution []byte
	err := tx.QueryRow(ctx, `SELECT status, input, solution, created_at, applied_at FROM app.route_plans WHERE id = $1 `+lock, id).
		Scan(&s.status, &input, &solution, &s.createdAt, &s.appliedAt)
	if err != nil {
		return s, apperr.FromDB(err)
	}
	if err := json.Unmarshal(input, &s.problem); err != nil {
		return s, err
	}
	return s, json.Unmarshal(solution, &s.solution)
}

// GetPlan busca uma proposta do tenant corrente.
func GetPlan(ctx context.Context, tx pgx.Tx, id string) (Plan, error) {
	s, err := load(ctx, tx, id, "")
	if err != nil {
		return Plan{}, err
	}
	return s.view(), nil
}

// StopPositions devolve a ordem de parada das entregas do entregador na rota vigente.
// Entrega reatribuída a outra pessoa não aparece.
func StopPositions(ctx context.Context, tx pgx.Tx, userID string) (map[string]int, error) {
	rows, err := tx.Query(ctx, `
		SELECT s.delivery_id, s.position
		  FROM app.couriers c
		  JOIN app.routes r ON r.tenant_id = c.tenant_id AND r.courier_id = c.id AND r.status = 'active'
		  JOIN app.route_stops s ON s.tenant_id = r.tenant_id AND s.route_id = r.id
		  JOIN app.deliveries d ON d.tenant_id = s.tenant_id AND d.id = s.delivery_id AND d.courier_id = c.id
		 WHERE c.user_id = $1`, userID)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var pos int
		if err := rows.Scan(&id, &pos); err != nil {
			return nil, apperr.FromDB(err)
		}
		out[id] = pos
	}
	return out, apperr.FromDB(rows.Err())
}
