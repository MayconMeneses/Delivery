package routing

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

// DefaultReason é o motivo gravado quando quem calcula não informa outro.
const DefaultReason = "replanejamento manual"

// Change resume, para um entregador, o que a proposta muda na rota vigente dele (§16:
// "versione reotimizações e registre motivo, diferenças e benefício esperado").
type Change struct {
	CourierID string `json:"courier_id"`
	// HadRoute: ele tinha rota vigente com entregas em aberto.
	HadRoute  bool     `json:"had_route"`
	Added     []string `json:"added"`
	Removed   []string `json:"removed"`
	Reordered bool     `json:"reordered"`
	// CurrentCost: custo da ordem vigente no mesmo retrato e com a mesma conta da proposta.
	// Só existe quando as duas têm exatamente as mesmas entregas; senão não são comparáveis.
	CurrentCost  *int64 `json:"current_cost"`
	ProposedCost int64  `json:"proposed_cost"`
}

// currentOrders devolve, por entregador, as entregas em aberto da rota vigente, na ordem dela.
func currentOrders(ctx context.Context, tx pgx.Tx) (map[string][]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT r.courier_id, s.delivery_id
		  FROM app.routes r
		  JOIN app.route_stops s ON s.tenant_id = r.tenant_id AND s.route_id = r.id
		  JOIN app.deliveries d ON d.tenant_id = s.tenant_id AND d.id = s.delivery_id
		 WHERE r.status = 'active' AND d.courier_id = r.courier_id
		   AND d.status IN ('assigned', 'picked_up', 'in_transit')
		 ORDER BY r.courier_id, s.position`)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var courier, delivery string
		if err := rows.Scan(&courier, &delivery); err != nil {
			return nil, apperr.FromDB(err)
		}
		out[courier] = append(out[courier], delivery)
	}
	return out, apperr.FromDB(rows.Err())
}

// changes compara cada rota proposta com a vigente. Precisa da matriz: roda antes de gravar.
func changes(p *Problem, s *Solution) []Change {
	jobIdx, courierIdx := map[string]int{}, map[string]int{}
	for i, j := range p.Jobs {
		jobIdx[j.DeliveryID] = i
	}
	for i, c := range p.Couriers {
		courierIdx[c.ID] = i
	}
	out := make([]Change, 0, len(s.Routes))
	for _, r := range s.Routes {
		ci, ok := courierIdx[r.CourierID]
		if !ok {
			continue
		}
		c := p.Couriers[ci]
		next := make([]string, 0, len(c.Frozen)+len(r.Stops))
		for _, f := range c.Frozen {
			next = append(next, f.DeliveryID)
		}
		proposed := make([]int, 0, len(r.Stops))
		for _, st := range r.Stops {
			next = append(next, st.DeliveryID)
			proposed = append(proposed, jobIdx[st.DeliveryID])
		}
		ch := Change{CourierID: c.ID, HadRoute: len(c.Current) > 0, Added: minus(next, c.Current), Removed: minus(c.Current, next)}
		ch.Reordered = !slices.Equal(keep(c.Current, next), keep(next, c.Current))
		_, ch.ProposedCost, _ = evaluate(p, ci, proposed)
		if ch.HadRoute && len(ch.Added) == 0 && len(ch.Removed) == 0 {
			var current []int
			for _, id := range c.Current {
				if j, isJob := jobIdx[id]; isJob { // as congeladas ficam fora da conta, como na proposta
					current = append(current, j)
				}
			}
			if _, cost, ok := evaluate(p, ci, current); ok {
				ch.CurrentCost = &cost
			}
		}
		out = append(out, ch)
	}
	return out
}

// minus: elementos de a que não estão em b, na ordem de a.
func minus(a, b []string) []string {
	out := []string{}
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// keep: elementos de a que também estão em b, na ordem de a.
func keep(a, b []string) []string {
	out := []string{}
	for _, x := range a {
		if slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}
