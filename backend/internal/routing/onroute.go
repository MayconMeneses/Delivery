package routing

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/platform/apperr"
)

// placeStarts define, para quem já está na rua, as paradas congeladas (a caminho) e o
// ponto de onde a rota recalculada começa. Sem rastreamento (M4), a posição é estimada:
//  1. com entrega a caminho: o endereço dela (a última que saiu);
//  2. senão, a última entrega concluída depois da coleta do que ele leva agora;
//  3. senão, o estabelecimento.
//
// Chamar depois de fechar p.Jobs: os pontos de partida vêm depois deles na matriz.
func placeStarts(ctx context.Context, tx pgx.Tx, p *Problem, held map[string][]openDelivery) error {
	var ids []string
	for _, c := range p.Couriers {
		if c.OnRoute {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	last, err := lastDelivered(ctx, tx, ids)
	if err != nil {
		return err
	}
	for i := range p.Couriers {
		c := &p.Couriers[i]
		if !c.OnRoute {
			continue
		}
		var going []openDelivery
		var tripStart *time.Time
		for _, d := range held[c.ID] {
			switch d.status {
			case deliveries.StatusInTransit:
				going = append(going, d)
			case deliveries.StatusPickedUp:
				if tripStart == nil || (d.pickedAt != nil && d.pickedAt.Before(*tripStart)) {
					tripStart = d.pickedAt
				}
			}
		}
		slices.SortStableFunc(going, func(a, b openDelivery) int { return compareTimes(a.departedAt, b.departedAt) })
		c.Frozen = []Held{}
		for _, d := range going {
			c.Frozen = append(c.Frozen, Held{d.job.DeliveryID, d.job.DeliveryVersion})
		}

		c.Start, c.StartNode = StartOrigin, 0
		var at *Point
		if n := len(going); n > 0 && going[n-1].lat != nil && going[n-1].lng != nil {
			c.Start, at = StartInExecution, &Point{*going[n-1].lat, *going[n-1].lng}
		} else if l, ok := last[c.ID]; ok && tripStart != nil && !l.at.Before(*tripStart) {
			c.Start, at = StartLastDelivered, &l.point
		}
		if at != nil {
			c.StartNode = 1 + len(p.Jobs) + len(p.Starts)
			p.Starts = append(p.Starts, *at)
		}
	}
	return nil
}

// compareTimes ordena por horário; sem horário vai para o fim.
func compareTimes(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return a.Compare(*b)
}

type delivered struct {
	at    time.Time
	point Point
}

// lastDelivered: a entrega concluída mais recente de cada entregador, com localização.
func lastDelivered(ctx context.Context, tx pgx.Tx, courierIDs []string) (map[string]delivered, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (d.courier_id) d.courier_id::text, d.finished_at,
		       public.ST_Y(o.addr_location::public.geometry), public.ST_X(o.addr_location::public.geometry)
		  FROM app.deliveries d JOIN app.orders o ON o.tenant_id = d.tenant_id AND o.id = d.order_id
		 WHERE d.status = 'delivered' AND d.courier_id = ANY($1::text[]::uuid[])
		   AND d.finished_at IS NOT NULL AND o.addr_location IS NOT NULL
		 ORDER BY d.courier_id, d.finished_at DESC`, courierIDs)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := map[string]delivered{}
	for rows.Next() {
		var id string
		var d delivered
		if err := rows.Scan(&id, &d.at, &d.point.Lat, &d.point.Lng); err != nil {
			return nil, apperr.FromDB(err)
		}
		out[id] = d
	}
	return out, apperr.FromDB(rows.Err())
}
