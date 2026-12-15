package routing

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/platform/apperr"
)

func stale(what string) error {
	return apperr.New(apperr.ErrConflict, "a operação mudou depois do cálculo (%s); calcule as rotas de novo", what)
}

// Apply transforma a proposta em rotas vigentes. Tudo ou nada: se qualquer fato mudou
// desde o retrato, nada é alterado.
//
// Ordem de bloqueio: proposta -> entregadores -> pedidos -> entregas (a mesma do resto do backend).
func Apply(ctx context.Context, tx pgx.Tx, actor, planID string) (Plan, error) {
	s, err := load(ctx, tx, planID, "FOR UPDATE")
	if err != nil {
		return Plan{}, err
	}
	if s.status != "proposed" {
		return Plan{}, apperr.New(apperr.ErrConflict, "esta proposta não pode ser aplicada (%s)", s.status)
	}
	if err := CheckStructure(&s.problem, &s.solution); err != nil {
		return Plan{}, apperr.New(apperr.ErrConflict, "proposta inconsistente: %v", err)
	}
	origin, err := GetOrigin(ctx, tx)
	if err != nil {
		return Plan{}, err
	}
	if origin == nil || origin.Version != s.problem.OriginVersion {
		return Plan{}, stale("ponto de saída")
	}
	if err := lockAndCheck(ctx, tx, s); err != nil {
		return Plan{}, err
	}

	jobs, couriers := map[string]Job{}, map[string]Courier{}
	for _, j := range s.problem.Jobs {
		jobs[j.DeliveryID] = j
	}
	for _, c := range s.problem.Couriers {
		couriers[c.ID] = c
	}
	for _, r := range s.solution.Routes {
		for _, st := range r.Stops {
			if j := jobs[st.DeliveryID]; j.FixedCourierID == "" {
				if _, err := deliveries.Assign(ctx, tx, actor, j.DeliveryID, r.CourierID, j.DeliveryVersion); err != nil {
					return Plan{}, err
				}
			}
		}
		if err := insertRoute(ctx, tx, planID, r, couriers[r.CourierID].Frozen); err != nil {
			return Plan{}, err
		}
	}
	var at time.Time
	if err := tx.QueryRow(ctx, `UPDATE app.route_plans SET status = 'applied', applied_at = now(), applied_by = $2
		WHERE id = $1 RETURNING applied_at`, planID, actor).Scan(&at); err != nil {
		return Plan{}, apperr.FromDB(err)
	}
	s.status, s.appliedAt = "applied", &at
	return s.view(), audit.Record(ctx, tx, actor, "route_plan.applied", "route_plan", planID, nil,
		map[string]any{"routes": s.solution.Routes, "reason": s.reason, "changes": s.changes})
}

// lockAndCheck trava entregadores, pedidos e entregas das rotas e compara com o retrato.
func lockAndCheck(ctx context.Context, tx pgx.Tx, s stored) error {
	inRoute := map[string]bool{}
	var courierIDs, orderIDs, deliveryIDs []string
	for _, r := range s.solution.Routes {
		courierIDs = append(courierIDs, r.CourierID)
		for _, st := range r.Stops {
			inRoute[st.DeliveryID] = true
		}
	}
	byOrder, byDelivery := map[string]Job{}, map[string]Job{}
	for _, j := range s.problem.Jobs {
		if !inRoute[j.DeliveryID] {
			continue
		}
		deliveryIDs, byDelivery[j.DeliveryID] = append(deliveryIDs, j.DeliveryID), j
		if !j.Carried { // o pedido da entrega coletada já saiu de "pronto"
			orderIDs, byOrder[j.OrderID] = append(orderIDs, j.OrderID), j
		}
	}

	if err := eachRow(ctx, tx, `SELECT id, status, version, '' FROM app.couriers
		 WHERE id = ANY($1::text[]::uuid[]) ORDER BY id FOR UPDATE`, courierIDs, "entregador", func(r row) bool {
		return r.status == "available"
	}); err != nil {
		return err
	}
	// Com o entregador travado, nenhuma atribuição nova entra; confere o que está com ele.
	for _, c := range s.problem.Couriers {
		if !slices.Contains(courierIDs, c.ID) {
			continue
		}
		same, err := sameOpenDeliveries(ctx, tx, c)
		if err != nil {
			return err
		}
		if !same {
			return stale("entregas do entregador")
		}
	}
	if err := eachRow(ctx, tx, `SELECT id, status, version, '' FROM app.orders
		 WHERE id = ANY($1::text[]::uuid[]) ORDER BY id FOR UPDATE`, orderIDs, "pedido", func(r row) bool {
		return r.status == "ready" && r.version == byOrder[r.id].OrderVersion
	}); err != nil {
		return err
	}
	return eachRow(ctx, tx, `SELECT id, status, version, coalesce(courier_id::text, '') FROM app.deliveries
		 WHERE id = ANY($1::text[]::uuid[]) ORDER BY id FOR UPDATE`, deliveryIDs, "entrega", func(r row) bool {
		j, want := byDelivery[r.id], deliveries.StatusPending
		switch {
		case j.Carried:
			want = deliveries.StatusPickedUp
		case j.FixedCourierID != "":
			want = deliveries.StatusAssigned
		}
		return r.version == j.DeliveryVersion && r.status == want && r.courier == j.FixedCourierID
	})
}

// insertRoute grava a nova revisão da rota: primeiro as paradas congeladas (a caminho),
// sem trecho calculado, depois as planejadas.
func insertRoute(ctx context.Context, tx pgx.Tx, planID string, r Route, frozen []Held) error {
	stops := make([]Stop, 0, len(frozen)+len(r.Stops))
	for _, f := range frozen {
		stops = append(stops, Stop{DeliveryID: f.DeliveryID})
	}
	stops = append(stops, r.Stops...)
	order := make([]string, len(stops))
	for i, st := range stops {
		order[i] = st.DeliveryID
	}
	same, err := unchanged(ctx, tx, r.CourierID, order)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE app.routes SET status = 'superseded', superseded_at = now()
		WHERE courier_id = $1 AND status = 'active'`, r.CourierID); err != nil {
		return apperr.FromDB(err)
	}
	var routeID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO app.routes (plan_id, courier_id, revision, distance_m, duration_s, acknowledged_at)
		SELECT $1::uuid, $2::uuid, coalesce(max(revision), 0) + 1, $3::bigint, $4::bigint, CASE WHEN $5::boolean THEN now() END
		  FROM app.routes WHERE courier_id = $2::uuid
		RETURNING id`, planID, r.CourierID, r.DistanceM, r.DurationS, same).Scan(&routeID); err != nil {
		return apperr.FromDB(err)
	}
	for i, st := range stops {
		if _, err := tx.Exec(ctx, `
			INSERT INTO app.route_stops (route_id, position, delivery_id, leg_m, arrival_s) VALUES ($1, $2, $3, $4, $5)`,
			routeID, i+1, st.DeliveryID, st.LegM, st.ArrivalS); err != nil {
			return apperr.FromDB(err)
		}
	}
	return nil
}
