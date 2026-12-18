package finance

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

// Pagamento do entregador (decisão D-07 de 2026-12-18). Só cálculo: nada é pago nem marcado
// como pago. Regras valem a partir da hora em que foram gravadas (hora do servidor, imposta
// pelo banco), então mudar a regra nunca reprecifica entrega já concluída.

const (
	PayNone         = "none"
	PayPerDelivery  = "per_delivery"
	PayDailyPlusPer = "daily_plus_per_delivery"
	MaxPayCents     = 100_000 // R$ 1.000,00 por entrega, diária ou viagem
	MaxPayRangeDays = 31
)

type PayRule struct {
	ID               string    `json:"id"`
	Kind             string    `json:"kind"`
	PerDeliveryCents int64     `json:"per_delivery_cents"`
	DailyCents       int64     `json:"daily_cents"`
	EffectiveFrom    time.Time `json:"effective_from"`
	CreatedBy        string    `json:"created_by"`
}

// ValidateRule confere a regra antes de gravar (o banco confere de novo).
func ValidateRule(kind string, perDelivery, daily int64) error {
	bad := func(msg string) error { return apperr.New(apperr.ErrInvalid, "%s", msg) }
	if perDelivery < 0 || daily < 0 || perDelivery > MaxPayCents || daily > MaxPayCents {
		return bad("valores entre zero e R$ 1.000,00")
	}
	switch kind {
	case PayNone:
		if perDelivery != 0 || daily != 0 {
			return bad("sem cálculo não leva valores")
		}
	case PayPerDelivery:
		if perDelivery == 0 || daily != 0 {
			return bad("valor por entrega maior que zero e sem diária")
		}
	case PayDailyPlusPer:
		if perDelivery == 0 || daily == 0 {
			return bad("diária e valor por entrega maiores que zero")
		}
	default:
		return bad("forma de pagamento inválida")
	}
	return nil
}

// SetRule grava uma regra nova, que vale a partir de agora.
func SetRule(ctx context.Context, tx pgx.Tx, actor, kind string, perDelivery, daily int64) (PayRule, error) {
	if err := ValidateRule(kind, perDelivery, daily); err != nil {
		return PayRule{}, err
	}
	var r PayRule
	err := tx.QueryRow(ctx, `
		INSERT INTO app.courier_pay_rules (kind, per_delivery_cents, daily_cents, created_by)
		VALUES ($1, $2, $3, $4)
		RETURNING id, kind, per_delivery_cents, daily_cents, effective_from, created_by`,
		kind, perDelivery, daily, actor).Scan(&r.ID, &r.Kind, &r.PerDeliveryCents, &r.DailyCents, &r.EffectiveFrom, &r.CreatedBy)
	if err != nil {
		return PayRule{}, apperr.FromDB(err)
	}
	return r, audit.Record(ctx, tx, actor, "courier_pay.rule_set", "courier_pay_rule", r.ID, nil, r)
}

// Rules devolve as regras, da mais nova para a mais velha (a primeira é a vigente).
func Rules(ctx context.Context, tx pgx.Tx) ([]PayRule, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, kind, per_delivery_cents, daily_cents, effective_from, created_by
		  FROM app.courier_pay_rules ORDER BY effective_from DESC, id DESC LIMIT 50`)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []PayRule{}
	for rows.Next() {
		var r PayRule
		if err := rows.Scan(&r.ID, &r.Kind, &r.PerDeliveryCents, &r.DailyCents, &r.EffectiveFrom, &r.CreatedBy); err != nil {
			return nil, apperr.FromDB(err)
		}
		out = append(out, r)
	}
	return out, apperr.FromDB(rows.Err())
}

type PayAdjustment struct {
	ID          string    `json:"id"`
	DeliveryID  string    `json:"delivery_id"`
	CourierID   string    `json:"courier_id"`
	Kind        string    `json:"kind"`
	AmountCents int64     `json:"amount_cents"`
	ReversesID  *string   `json:"reverses_id"`
	Reason      string    `json:"reason"`
	RecordedBy  string    `json:"recorded_by"`
	RecordedAt  time.Time `json:"recorded_at"`
}

func cleanReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 200 {
		return "", apperr.New(apperr.ErrInvalid, "motivo obrigatório, até 200 caracteres")
	}
	return reason, nil
}

func insertAdjustment(ctx context.Context, tx pgx.Tx, actor, action, deliveryID, courierID, kind string, amount int64, reverses, afterReversal *string, reason string) (PayAdjustment, error) {
	var a PayAdjustment
	err := tx.QueryRow(ctx, `
		INSERT INTO app.courier_pay_adjustments (delivery_id, courier_id, kind, amount_cents, reverses_id, after_reversal_id, reason, recorded_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, delivery_id, courier_id, kind, amount_cents, reverses_id, reason, recorded_by, recorded_at`,
		deliveryID, courierID, kind, amount, reverses, afterReversal, reason, actor).
		Scan(&a.ID, &a.DeliveryID, &a.CourierID, &a.Kind, &a.AmountCents, &a.ReversesID, &a.Reason, &a.RecordedBy, &a.RecordedAt)
	if err != nil {
		return PayAdjustment{}, apperr.FromDB(err)
	}
	return a, audit.Record(ctx, tx, actor, action, "courier_pay_adjustment", a.ID, nil, a)
}

// PayTrip paga uma viagem que não deu certo. Só entrega com insucesso; o entregador vem da
// entrega (nunca do pedido HTTP). Um pagamento ativo por viagem: pagar de novo só depois de
// estornar, e o novo pagamento fica preso ao estorno que o liberou (o banco garante).
func PayTrip(ctx context.Context, tx pgx.Tx, actor, deliveryID string, amount int64, reason string) (PayAdjustment, error) {
	reason, err := cleanReason(reason)
	if err != nil {
		return PayAdjustment{}, err
	}
	if amount <= 0 || amount > MaxPayCents {
		return PayAdjustment{}, apperr.New(apperr.ErrInvalid, "valor da viagem maior que zero e até R$ 1.000,00")
	}
	var status, courierID string
	err = tx.QueryRow(ctx, `SELECT status, coalesce(courier_id::text, '') FROM app.deliveries WHERE id = $1 FOR UPDATE`, deliveryID).
		Scan(&status, &courierID)
	if err != nil {
		return PayAdjustment{}, apperr.FromDB(err)
	}
	if status != "failed" || courierID == "" {
		return PayAdjustment{}, apperr.New(apperr.ErrInvalid, "só se paga viagem de entrega com insucesso")
	}
	// A entrega está travada acima, então a leitura abaixo não corre com outro pagamento.
	var active bool
	var freeReversal *string
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM app.courier_pay_adjustments p
		                WHERE p.delivery_id = $1 AND p.kind = 'trip_pay'
		                  AND NOT EXISTS (SELECT 1 FROM app.courier_pay_adjustments r WHERE r.reverses_id = p.id)),
		       (SELECT r.id::text FROM app.courier_pay_adjustments r
		         WHERE r.delivery_id = $1 AND r.kind = 'reversal'
		           AND NOT EXISTS (SELECT 1 FROM app.courier_pay_adjustments p WHERE p.after_reversal_id = r.id)
		         LIMIT 1)`, deliveryID).Scan(&active, &freeReversal)
	if err != nil {
		return PayAdjustment{}, apperr.FromDB(err)
	}
	if active {
		return PayAdjustment{}, apperr.New(apperr.ErrConflict, "esta viagem já está paga; para mudar o valor, estorne antes")
	}
	return insertAdjustment(ctx, tx, actor, "courier_pay.trip_paid", deliveryID, courierID, "trip_pay", amount, nil, freeReversal, reason)
}

// ReverseAdjustment desfaz o pagamento de uma viagem, com motivo. Estorno de estorno: 409.
func ReverseAdjustment(ctx context.Context, tx pgx.Tx, actor, id, reason string) (PayAdjustment, error) {
	reason, err := cleanReason(reason)
	if err != nil {
		return PayAdjustment{}, err
	}
	var deliveryID, courierID, kind string
	var amount int64
	err = tx.QueryRow(ctx, `SELECT delivery_id, courier_id, kind, amount_cents FROM app.courier_pay_adjustments WHERE id = $1`, id).
		Scan(&deliveryID, &courierID, &kind, &amount)
	if err != nil {
		return PayAdjustment{}, apperr.FromDB(err)
	}
	if kind != "trip_pay" {
		return PayAdjustment{}, apperr.New(apperr.ErrConflict, "estorno não se estorna")
	}
	return insertAdjustment(ctx, tx, actor, "courier_pay.trip_reversed", deliveryID, courierID, "reversal", -amount, &id, nil, reason)
}

// ParseRange lê o período (AAAA-MM-DD); vazio = hoje. No máximo 31 dias.
func ParseRange(from, to string) (*time.Time, *time.Time, error) {
	f, err := ParseDate(from)
	if err != nil {
		return nil, nil, err
	}
	t, err := ParseDate(to)
	if err != nil {
		return nil, nil, err
	}
	if f == nil && t != nil || f != nil && t == nil {
		return nil, nil, apperr.New(apperr.ErrInvalid, "informe as duas datas do período, ou nenhuma")
	}
	if f != nil && (t.Before(*f) || t.Sub(*f) > (MaxPayRangeDays-1)*24*time.Hour) {
		return nil, nil, apperr.New(apperr.ErrInvalid, "período de 1 a %d dias, com início antes do fim", MaxPayRangeDays)
	}
	return f, t, nil
}

type CourierPay struct {
	CourierID        string `json:"courier_id"`
	Name             string `json:"name"`
	Deliveries       int64  `json:"deliveries"`
	PerDeliveryCents int64  `json:"per_delivery_cents"`
	Days             int64  `json:"days"`
	DailyCents       int64  `json:"daily_cents"`
	AdjustmentsCents int64  `json:"adjustments_cents"`
	TotalCents       int64  `json:"total_cents"`
}

type FailedTrip struct {
	DeliveryID    string    `json:"delivery_id"`
	OrderID       string    `json:"order_id"`
	CourierID     string    `json:"courier_id"`
	CourierName   string    `json:"courier_name"`
	FinishedAt    time.Time `json:"finished_at"`
	FailureReason string    `json:"failure_reason"`
	PaidCents     int64     `json:"paid_cents"`
	AdjustmentID  *string   `json:"adjustment_id"` // pagamento vigente (não estornado), se houver
	Reversed      bool      `json:"reversed"`      // já houve estorno (pode ser paga de novo)
}

type PayReport struct {
	From        string       `json:"from"`
	To          string       `json:"to"`
	Timezone    string       `json:"timezone"`
	Couriers    []CourierPay `json:"couriers"`
	FailedTrips []FailedTrip `json:"failed_trips"`
}

// periodCTE calcula os limites do período no fuso do estabelecimento ($1 e $2 = datas ou nulo = hoje).
const periodCTE = `
	t AS (SELECT timezone AS tz FROM app.tenants WHERE id = app.current_tenant()),
	b AS (SELECT tz, coalesce($1::date, (now() AT TIME ZONE tz)::date) AS f,
	             coalesce($2::date, (now() AT TIME ZONE tz)::date) AS l FROM t),
	r AS (SELECT tz, f, l, (f::timestamp AT TIME ZONE tz) AS lo, ((l + 1)::timestamp AT TIME ZONE tz) AS hi FROM b)`

// Pay calcula o pagamento do período. courierID nil = todos (painel); senão só aquele.
//   - entrega concluída: valor por entrega da regra vigente na hora em que foi concluída;
//   - diária: um dia conta se o entregador concluiu ao menos uma entrega naquele dia (fuso da
//     loja), com a regra vigente na primeira entrega do dia (regra provisória, ver d07);
//   - viagem sem sucesso: só se o gerente pagou (ajuste), no dia da viagem.
func Pay(ctx context.Context, tx pgx.Tx, from, to *time.Time, courierID *string) (PayReport, error) {
	var rep PayReport
	var f, l time.Time
	if err := tx.QueryRow(ctx, `WITH `+periodCTE+` SELECT tz, f, l FROM r`, from, to).Scan(&rep.Timezone, &f, &l); err != nil {
		return PayReport{}, apperr.FromDB(err)
	}
	rep.From, rep.To = f.Format("2006-01-02"), l.Format("2006-01-02")
	rows, err := tx.Query(ctx, `
		WITH `+periodCTE+`,
		d AS (
		  SELECT dl.courier_id, dl.finished_at, (dl.finished_at AT TIME ZONE r.tz)::date AS day,
		         coalesce(pr.kind, 'none') AS kind, coalesce(pr.per_delivery_cents, 0) AS per, coalesce(pr.daily_cents, 0) AS daily
		    FROM app.deliveries dl CROSS JOIN r
		    LEFT JOIN LATERAL (
		      SELECT kind, per_delivery_cents, daily_cents FROM app.courier_pay_rules p
		       WHERE p.effective_from <= dl.finished_at ORDER BY p.effective_from DESC, p.id DESC LIMIT 1) pr ON true
		   WHERE dl.status = 'delivered' AND dl.finished_at >= r.lo AND dl.finished_at < r.hi
		     AND ($3::uuid IS NULL OR dl.courier_id = $3)),
		per AS (SELECT courier_id, count(*) AS n, sum(per) FILTER (WHERE kind <> 'none') AS total FROM d GROUP BY courier_id),
		first_of_day AS (SELECT DISTINCT ON (courier_id, day) courier_id, kind, daily FROM d ORDER BY courier_id, day, finished_at),
		days AS (SELECT courier_id, count(*) AS n, sum(daily) FILTER (WHERE kind = 'daily_plus_per_delivery') AS total
		           FROM first_of_day GROUP BY courier_id),
		adj AS (
		  SELECT a.courier_id, sum(a.amount_cents) AS total
		    FROM app.courier_pay_adjustments a
		    JOIN app.deliveries dl ON dl.tenant_id = a.tenant_id AND dl.id = a.delivery_id CROSS JOIN r
		   WHERE dl.finished_at >= r.lo AND dl.finished_at < r.hi AND ($3::uuid IS NULL OR a.courier_id = $3)
		   GROUP BY a.courier_id)
		SELECT c.id, c.name, coalesce(per.n, 0), coalesce(per.total, 0), coalesce(days.n, 0), coalesce(days.total, 0), coalesce(adj.total, 0)
		  FROM app.couriers c
		  LEFT JOIN per ON per.courier_id = c.id
		  LEFT JOIN days ON days.courier_id = c.id
		  LEFT JOIN adj ON adj.courier_id = c.id
		 WHERE (per.n IS NOT NULL OR adj.total IS NOT NULL) AND ($3::uuid IS NULL OR c.id = $3)
		 ORDER BY c.name LIMIT 500`, from, to, courierID)
	if err != nil {
		return PayReport{}, apperr.FromDB(err)
	}
	rep.Couriers = []CourierPay{}
	for rows.Next() {
		var c CourierPay
		if err := rows.Scan(&c.CourierID, &c.Name, &c.Deliveries, &c.PerDeliveryCents, &c.Days, &c.DailyCents, &c.AdjustmentsCents); err != nil {
			rows.Close()
			return PayReport{}, apperr.FromDB(err)
		}
		c.TotalCents = c.PerDeliveryCents + c.DailyCents + c.AdjustmentsCents
		rep.Couriers = append(rep.Couriers, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return PayReport{}, apperr.FromDB(err)
	}
	rep.FailedTrips, err = failedTrips(ctx, tx, from, to, courierID)
	return rep, err
}

func failedTrips(ctx context.Context, tx pgx.Tx, from, to *time.Time, courierID *string) ([]FailedTrip, error) {
	rows, err := tx.Query(ctx, `
		WITH `+periodCTE+`
		SELECT dl.id, dl.order_id, dl.courier_id, c.name, dl.finished_at, coalesce(dl.failure_reason, ''),
		       coalesce((SELECT sum(a.amount_cents) FROM app.courier_pay_adjustments a WHERE a.delivery_id = dl.id), 0),
		       (SELECT a.id::text FROM app.courier_pay_adjustments a
		         WHERE a.delivery_id = dl.id AND a.kind = 'trip_pay'
		           AND NOT EXISTS (SELECT 1 FROM app.courier_pay_adjustments x WHERE x.reverses_id = a.id)),
		       EXISTS (SELECT 1 FROM app.courier_pay_adjustments a WHERE a.delivery_id = dl.id AND a.kind = 'reversal')
		  FROM app.deliveries dl CROSS JOIN r
		  JOIN app.couriers c ON c.tenant_id = dl.tenant_id AND c.id = dl.courier_id
		 WHERE dl.status = 'failed' AND dl.finished_at >= r.lo AND dl.finished_at < r.hi
		   AND ($3::uuid IS NULL OR dl.courier_id = $3)
		 ORDER BY dl.finished_at LIMIT 500`, from, to, courierID)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []FailedTrip{}
	for rows.Next() {
		var v FailedTrip
		if err := rows.Scan(&v.DeliveryID, &v.OrderID, &v.CourierID, &v.CourierName, &v.FinishedAt, &v.FailureReason,
			&v.PaidCents, &v.AdjustmentID, &v.Reversed); err != nil {
			return nil, apperr.FromDB(err)
		}
		out = append(out, v)
	}
	return out, apperr.FromDB(rows.Err())
}

// CourierIDForUser devolve o entregador vinculado ao usuário logado.
func CourierIDForUser(ctx context.Context, tx pgx.Tx, userID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM app.couriers WHERE user_id = $1`, userID).Scan(&id)
	return id, apperr.FromDB(err)
}
