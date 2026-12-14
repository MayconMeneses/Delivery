package routing

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

// Notice é a rota vigente que o entregador ainda não confirmou.
type Notice struct {
	RouteID   string    `json:"route_id"`
	Revision  int32     `json:"revision"`
	CreatedAt time.Time `json:"created_at"`
}

// Ack é a resposta da confirmação.
type Ack struct {
	RouteID        string    `json:"route_id"`
	Revision       int32     `json:"revision"`
	AcknowledgedAt time.Time `json:"acknowledged_at"`
}

// ActiveRoute resume, para o painel, a rota vigente de cada entregador.
type ActiveRoute struct {
	CourierID      string     `json:"courier_id"`
	RouteID        string     `json:"route_id"`
	Revision       int32      `json:"revision"`
	CreatedAt      time.Time  `json:"created_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
}

// hasOpenStop: a rota r ainda tem entrega em aberto com o entregador. Rota já cumprida
// continua "active" até a próxima, mas não tem mais o que avisar.
const hasOpenStop = `EXISTS (SELECT 1 FROM app.route_stops s
	JOIN app.deliveries d ON d.tenant_id = s.tenant_id AND d.id = s.delivery_id
	WHERE s.tenant_id = r.tenant_id AND s.route_id = r.id AND d.courier_id = r.courier_id
	  AND d.status IN ('assigned', 'picked_up', 'in_transit'))`

// PendingNotice devolve a rota vigente ainda não confirmada pelo entregador do usuário, ou nil.
func PendingNotice(ctx context.Context, tx pgx.Tx, userID string) (*Notice, error) {
	var n Notice
	err := tx.QueryRow(ctx, `
		SELECT r.id, r.revision, r.created_at
		  FROM app.couriers c
		  JOIN app.routes r ON r.tenant_id = c.tenant_id AND r.courier_id = c.id AND r.status = 'active'
		 WHERE c.user_id = $1 AND r.acknowledged_at IS NULL AND `+hasOpenStop, userID).Scan(&n.RouteID, &n.Revision, &n.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	return &n, nil
}

// Acknowledge registra que o entregador viu a rota. Repetir não muda a hora gravada.
// Rota de outro entregador parece inexistente; rota já substituída é conflito (há outra mais nova).
func Acknowledge(ctx context.Context, tx pgx.Tx, userID, routeID string) (Ack, error) {
	var status string
	var at *time.Time
	a := Ack{RouteID: routeID}
	err := tx.QueryRow(ctx, `
		SELECT r.status, r.revision, r.acknowledged_at
		  FROM app.routes r
		  JOIN app.couriers c ON c.tenant_id = r.tenant_id AND c.id = r.courier_id
		 WHERE r.id = $2 AND c.user_id = $1
		   FOR UPDATE OF r`, userID, routeID).Scan(&status, &a.Revision, &at)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return a, apperr.New(apperr.ErrNotFound, "rota")
		}
		return a, apperr.FromDB(err)
	}
	if status != "active" {
		return a, apperr.New(apperr.ErrConflict, "a rota mudou de novo; veja a nova ordem")
	}
	if at != nil {
		a.AcknowledgedAt = *at
		return a, nil
	}
	if err := tx.QueryRow(ctx, `UPDATE app.routes SET acknowledged_at = now() WHERE id = $1 RETURNING acknowledged_at`,
		routeID).Scan(&a.AcknowledgedAt); err != nil {
		return a, apperr.FromDB(err)
	}
	return a, audit.Record(ctx, tx, userID, "route.acknowledged", "route", routeID, nil, a)
}

// ActiveRoutes lista a rota vigente de cada entregador que ainda tem entrega aberta, com a confirmação.
func ActiveRoutes(ctx context.Context, tx pgx.Tx) ([]ActiveRoute, error) {
	rows, err := tx.Query(ctx, `SELECT r.courier_id, r.id, r.revision, r.created_at, r.acknowledged_at
		FROM app.routes r WHERE r.status = 'active' AND `+hasOpenStop+` ORDER BY r.created_at`)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []ActiveRoute{}
	for rows.Next() {
		var r ActiveRoute
		if err := rows.Scan(&r.CourierID, &r.RouteID, &r.Revision, &r.CreatedAt, &r.AcknowledgedAt); err != nil {
			return nil, apperr.FromDB(err)
		}
		out = append(out, r)
	}
	return out, apperr.FromDB(rows.Err())
}

// unchanged: a revisão vigente já foi confirmada e a nova mantém exatamente a ordem das
// entregas ainda abertas. Então nada mudou para o entregador e não há o que avisar.
func unchanged(ctx context.Context, tx pgx.Tx, courierID string, next []string) (bool, error) {
	var at *time.Time
	var prev []string
	err := tx.QueryRow(ctx, `
		SELECT r.acknowledged_at,
		       coalesce(array_agg(s.delivery_id::text ORDER BY s.position) FILTER (WHERE d.id IS NOT NULL), '{}')
		  FROM app.routes r
		  LEFT JOIN app.route_stops s ON s.tenant_id = r.tenant_id AND s.route_id = r.id
		  LEFT JOIN app.deliveries d ON d.tenant_id = s.tenant_id AND d.id = s.delivery_id
		        AND d.courier_id = r.courier_id AND d.status IN ('assigned', 'picked_up', 'in_transit')
		 WHERE r.courier_id = $1 AND r.status = 'active'
		 GROUP BY r.id, r.acknowledged_at`, courierID).Scan(&at, &prev)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, apperr.FromDB(err)
	}
	return at != nil && slices.Equal(prev, next), nil
}
