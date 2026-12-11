package routing

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/platform/ids"
)

// PlanInput são as escolhas de quem pede o cálculo.
type PlanInput struct {
	MaxStopsPerCourier int `json:"max_stops_per_courier"` // 0 = padrão
}

type openDelivery struct {
	job                          Job
	status, courier, orderStatus string
	lat, lng                     *float64
}

// out: já coletada, em poder do entregador.
func (d openDelivery) out() bool {
	return d.status == deliveries.StatusPickedUp || d.status == deliveries.StatusInTransit
}

// Snapshot monta o retrato da operação. Regras deste incremento:
//   - só pedidos prontos e com localização;
//   - só entregadores disponíveis e sem nada coletado (novas saídas);
//   - entrega já atribuída fica com o mesmo entregador: trocar é decisão humana.
func Snapshot(ctx context.Context, tx pgx.Tx, in PlanInput) (*Problem, error) {
	if in.MaxStopsPerCourier == 0 {
		in.MaxStopsPerCourier = defaultStops
	}
	if in.MaxStopsPerCourier < 1 || in.MaxStopsPerCourier > maxStops {
		return nil, apperr.New(apperr.ErrInvalid, "paradas por entregador deve ficar entre 1 e %d", maxStops)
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
		OriginVersion: origin.Version, Jobs: []Job{}, Excluded: []Unallocated{},
		Params: Params{MaxStopsPerCourier: in.MaxStopsPerCourier, ServiceS: 180, CourierUseS: 300, ReturnToOrigin: origin.ReturnToOrigin}}

	onRoute, held := map[string]bool{}, map[string][]string{}
	for _, d := range open {
		if d.courier != "" {
			held[d.courier] = append(held[d.courier], d.job.DeliveryID)
		}
		if d.out() {
			onRoute[d.courier] = true
		}
	}
	if p.Couriers, err = freeCouriers(ctx, tx, onRoute, held); err != nil {
		return nil, err
	}
	plannable := map[string]bool{}
	for _, c := range p.Couriers {
		plannable[c.ID] = true
	}

	fixed := map[string]int{}
	for _, d := range open {
		if d.out() {
			continue
		}
		reason := ""
		switch {
		case onRoute[d.courier]:
			reason = ReasonCourierOnRoute
		case d.courier != "" && !plannable[d.courier]:
			reason = ReasonCourierUnavailable
		case d.orderStatus != "ready":
			reason = ReasonNotReady
		case d.lat == nil || d.lng == nil:
			reason = ReasonNoLocation
		}
		if reason != "" {
			p.Excluded = append(p.Excluded, Unallocated{d.job.DeliveryID, reason})
			continue
		}
		d.job.Location, d.job.FixedCourierID = Point{*d.lat, *d.lng}, d.courier
		if d.courier != "" {
			fixed[d.courier]++
		}
		p.Jobs = append(p.Jobs, d.job)
	}
	if len(p.Jobs) > maxJobs {
		return nil, apperr.New(apperr.ErrInvalid, "mais de %d entregas para planejar de uma vez", maxJobs)
	}
	for i := range p.Couriers {
		c := &p.Couriers[i]
		// O que já está com ele e fora do cálculo ocupa vaga; o já atribuído sempre cabe.
		outside := len(c.OpenDeliveryIDs) - fixed[c.ID]
		c.MaxStops = max(in.MaxStopsPerCourier-outside, fixed[c.ID])
	}
	return p, nil
}

func freeCouriers(ctx context.Context, tx pgx.Tx, onRoute map[string]bool, held map[string][]string) ([]Courier, error) {
	rows, err := tx.Query(ctx, `SELECT id, vehicle FROM app.couriers WHERE status = 'available' ORDER BY id`)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []Courier{}
	for rows.Next() {
		c := Courier{}
		if err := rows.Scan(&c.ID, &c.Profile); err != nil {
			return nil, apperr.FromDB(err)
		}
		if onRoute[c.ID] {
			continue
		}
		c.OpenDeliveryIDs = append([]string{}, held[c.ID]...)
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
		       public.ST_Y(o.addr_location::public.geometry), public.ST_X(o.addr_location::public.geometry)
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
			&d.status, &d.courier, &d.orderStatus, &d.lat, &d.lng); err != nil {
			return nil, apperr.FromDB(err)
		}
		out = append(out, d)
	}
	return out, apperr.FromDB(rows.Err())
}
