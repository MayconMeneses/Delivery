package routing

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/platform/ids"
)

// PlanInput são as escolhas de quem pede o cálculo.
type PlanInput struct {
	MaxStopsPerCourier int `json:"max_stops_per_courier"` // 0 = padrão
	// Reason: por que replanejar agora (vazio = DefaultReason). Fica com a proposta, não vai ao motor.
	Reason string `json:"reason"`
}

// NormalReason limpa o motivo e aplica o padrão.
func (in PlanInput) NormalReason() string {
	if r := strings.TrimSpace(in.Reason); r != "" {
		return r
	}
	return DefaultReason
}

type openDelivery struct {
	job                          Job
	status, courier, orderStatus string
	lat, lng                     *float64
	pickedAt, departedAt         *time.Time
}

// out: já coletada, em poder do entregador.
func (d openDelivery) out() bool {
	return d.status == deliveries.StatusPickedUp || d.status == deliveries.StatusInTransit
}

// Snapshot monta o retrato da operação. Regras deste incremento (política provisória, D-06):
//   - só pedidos prontos e com localização;
//   - entrega já atribuída fica com o mesmo entregador: trocar é decisão humana;
//   - quem já está na rua entra só com o que carrega: a sequência pode mudar, o entregador
//     não; entregas a caminho ficam congeladas à frente; pedido novo não entra na rota dele.
func Snapshot(ctx context.Context, tx pgx.Tx, in PlanInput) (*Problem, error) {
	if in.MaxStopsPerCourier == 0 {
		in.MaxStopsPerCourier = defaultStops
	}
	if in.MaxStopsPerCourier < 1 || in.MaxStopsPerCourier > maxStops {
		return nil, apperr.New(apperr.ErrInvalid, "paradas por entregador deve ficar entre 1 e %d", maxStops)
	}
	if utf8.RuneCountInString(in.NormalReason()) > 200 {
		return nil, apperr.New(apperr.ErrInvalid, "o motivo deve ter no máximo 200 caracteres")
	}
	origin, err := GetOrigin(ctx, tx)
	if err != nil {
		return nil, err
	}
	if origin == nil {
		return nil, apperr.New(apperr.ErrConflict, "marque o ponto de saída do estabelecimento antes de planejar rotas")
	}
	open, err := openDeliveries(ctx, tx)
	if err != nil {
		return nil, err
	}
	p := &Problem{ContractVersion: ContractVersion, RunID: ids.New(), Origin: Point{origin.Lat, origin.Lng},
		OriginVersion: origin.Version, Jobs: []Job{}, Starts: []Point{}, Excluded: []Unallocated{},
		Params: Params{MaxStopsPerCourier: in.MaxStopsPerCourier, ServiceS: 180, CourierUseS: 300, ReturnToOrigin: origin.ReturnToOrigin}}

	onRoute, held := map[string]bool{}, map[string][]openDelivery{}
	for _, d := range open {
		if d.courier != "" {
			held[d.courier] = append(held[d.courier], d)
		}
		if d.out() {
			onRoute[d.courier] = true
		}
	}
	if p.Couriers, err = freeCouriers(ctx, tx, onRoute, held); err != nil {
		return nil, err
	}
	current, err := currentOrders(ctx, tx)
	if err != nil {
		return nil, err
	}
	for i := range p.Couriers {
		p.Couriers[i].Current = current[p.Couriers[i].ID]
	}
	plannable := map[string]bool{}
	for _, c := range p.Couriers {
		plannable[c.ID] = true
	}

	fixed := map[string]int{}
	for _, d := range open {
		if d.status == deliveries.StatusInTransit {
			continue // parada em execução: congelada, fora do cálculo
		}
		reason := ""
		switch {
		case d.courier != "" && !plannable[d.courier]:
			reason = ReasonCourierUnavailable
		case onRoute[d.courier] && !d.out():
			reason = ReasonCourierOnRoute
		case !d.out() && d.orderStatus != "ready":
			reason = ReasonNotReady
		case d.lat == nil || d.lng == nil:
			reason = ReasonNoLocation
		}
		if reason != "" {
			p.Excluded = append(p.Excluded, Unallocated{d.job.DeliveryID, reason})
			continue
		}
		d.job.Location, d.job.FixedCourierID, d.job.Carried = Point{*d.lat, *d.lng}, d.courier, d.out()
		if d.courier != "" {
			fixed[d.courier]++
		}
		p.Jobs = append(p.Jobs, d.job)
	}
	if len(p.Jobs) > maxJobs {
		return nil, apperr.New(apperr.ErrInvalid, "mais de %d entregas para planejar de uma vez", maxJobs)
	}
	kept := p.Couriers[:0]
	for _, c := range p.Couriers {
		if c.OnRoute {
			// Na rua: só o que carrega. Sem nada a reordenar, não entra no cálculo.
			if c.MaxStops = fixed[c.ID]; c.MaxStops == 0 {
				continue
			}
		} else {
			// O que já está com ele e fora do cálculo ocupa vaga; o já atribuído sempre cabe.
			outside := len(c.Open) - fixed[c.ID]
			c.MaxStops = max(in.MaxStopsPerCourier-outside, fixed[c.ID])
		}
		kept = append(kept, c)
	}
	p.Couriers = kept
	return p, placeStarts(ctx, tx, p, held)
}

func freeCouriers(ctx context.Context, tx pgx.Tx, onRoute map[string]bool, held map[string][]openDelivery) ([]Courier, error) {
	rows, err := tx.Query(ctx, `SELECT id, vehicle FROM app.couriers WHERE status = 'available' ORDER BY id`)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []Courier{}
	for rows.Next() {
		c := Courier{Open: []Held{}}
		if err := rows.Scan(&c.ID, &c.Profile); err != nil {
			return nil, apperr.FromDB(err)
		}
		c.OnRoute = onRoute[c.ID]
		for _, d := range held[c.ID] {
			c.Open = append(c.Open, Held{d.job.DeliveryID, d.job.DeliveryVersion})
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.FromDB(err)
	}
	if len(out) > maxCouriers {
		return nil, apperr.New(apperr.ErrInvalid, "mais de %d entregadores disponíveis", maxCouriers)
	}
	return out, nil
}

func openDeliveries(ctx context.Context, tx pgx.Tx) ([]openDelivery, error) {
	rows, err := tx.Query(ctx, `
		SELECT d.id, d.order_id, d.version, o.version, o.priority, d.status, coalesce(d.courier_id::text, ''), o.status,
		       public.ST_Y(o.addr_location::public.geometry), public.ST_X(o.addr_location::public.geometry),
		       d.picked_up_at, d.departed_at
		  FROM app.deliveries d JOIN app.orders o ON o.tenant_id = d.tenant_id AND o.id = d.order_id
		 WHERE d.status IN ('pending', 'assigned', 'picked_up', 'in_transit')
		 ORDER BY o.created_at, d.id`)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	var out []openDelivery
	for rows.Next() {
		var d openDelivery
		if err := rows.Scan(&d.job.DeliveryID, &d.job.OrderID, &d.job.DeliveryVersion, &d.job.OrderVersion, &d.job.Priority,
			&d.status, &d.courier, &d.orderStatus, &d.lat, &d.lng, &d.pickedAt, &d.departedAt); err != nil {
			return nil, apperr.FromDB(err)
		}
		out = append(out, d)
	}
	return out, apperr.FromDB(rows.Err())
}
