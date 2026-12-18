package finance

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

// Daily é o fechamento de um dia do estabelecimento. O dia é o do fuso do estabelecimento e
// conta pela hora em que o servidor gravou (recorded_at), nunca pela hora do aparelho, que
// pode estar errada ou ter ficado dias sem rede.
type Daily struct {
	Date           string           `json:"date"`
	Timezone       string           `json:"timezone"`
	ByMethod       map[string]int64 `json:"by_method"`
	ReceiptsCents  int64            `json:"receipts_cents"`
	ReversalsCents int64            `json:"reversals_cents"`
	NetCents       int64            `json:"net_cents"`
	HandedCents    int64            `json:"handed_cents"`
	Divergences    []Divergence     `json:"divergences"`
}

// Divergence é um pedido do dia que precisa de conferência.
type Divergence struct {
	OrderID       string  `json:"order_id"`
	CustomerName  string  `json:"customer_name"`
	Kind          string  `json:"kind"`
	TotalCents    int64   `json:"total_cents"`
	ReceivedCents int64   `json:"received_cents"`
	CourierName   *string `json:"courier_name"`
}

// Tipos de divergência, em ordem de prioridade (um por pedido).
const (
	DivCancelledWithReceipt = "cancelled_with_receipt"
	DivFailedWithReceipt    = "failed_with_receipt"
	DivReceivedOnPaid       = "received_on_paid"
	DivDeliveredNoReceipt   = "delivered_without_receipt"
	DivAmountMismatch       = "amount_mismatch"
)

// ParseDate lê a data do relatório (AAAA-MM-DD); vazio = hoje.
func ParseDate(raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	d, err := time.Parse("2006-01-02", raw)
	if err != nil || d.Year() < 2000 || d.Year() > 2100 {
		return nil, apperr.New(apperr.ErrInvalid, "data inválida: use AAAA-MM-DD")
	}
	return &d, nil
}

// DailyReport monta o fechamento do dia (date nil = hoje no fuso do estabelecimento).
// Entram nas divergências os pedidos com entrega encerrada, cancelamento ou lançamento no dia;
// o recebido de cada um é a soma de todos os lançamentos dele, de qualquer dia.
func DailyReport(ctx context.Context, tx pgx.Tx, date *time.Time) (Daily, error) {
	var d Daily
	var day time.Time
	var cash, card, pix int64
	err := tx.QueryRow(ctx, `
		WITH t AS (SELECT timezone AS tz FROM app.tenants WHERE id = app.current_tenant()),
		     b AS (SELECT tz, coalesce($1::date, (now() AT TIME ZONE tz)::date) AS day FROM t),
		     r AS (SELECT tz, day, (day::timestamp AT TIME ZONE tz) AS lo, ((day + 1)::timestamp AT TIME ZONE tz) AS hi FROM b)
		SELECT r.tz, r.day,
		       coalesce(sum(e.amount_cents) FILTER (WHERE e.method = 'cash'), 0),
		       coalesce(sum(e.amount_cents) FILTER (WHERE e.method = 'card'), 0),
		       coalesce(sum(e.amount_cents) FILTER (WHERE e.method = 'pix'), 0),
		       coalesce(sum(e.amount_cents) FILTER (WHERE e.kind = 'receipt'), 0),
		       coalesce(sum(e.amount_cents) FILTER (WHERE e.kind = 'reversal'), 0),
		       (SELECT coalesce(sum(h.amount_cents), 0) FROM app.cash_handovers h
		         WHERE h.received_at >= r.lo AND h.received_at < r.hi)
		  FROM r LEFT JOIN app.payment_entries e ON e.recorded_at >= r.lo AND e.recorded_at < r.hi
		 GROUP BY r.tz, r.day, r.lo, r.hi`, date).
		Scan(&d.Timezone, &day, &cash, &card, &pix, &d.ReceiptsCents, &d.ReversalsCents, &d.HandedCents)
	if err != nil {
		return Daily{}, apperr.FromDB(err)
	}
	d.Date = day.Format("2006-01-02")
	d.ByMethod = map[string]int64{"cash": cash, "card": card, "pix": pix}
	d.NetCents = d.ReceiptsCents + d.ReversalsCents
	d.Divergences, err = divergences(ctx, tx, d.Timezone, day)
	return d, err
}

func divergences(ctx context.Context, tx pgx.Tx, tz string, day time.Time) ([]Divergence, error) {
	rows, err := tx.Query(ctx, `
		WITH r AS (SELECT ($2::date::timestamp AT TIME ZONE $1) AS lo, (($2::date + 1)::timestamp AT TIME ZONE $1) AS hi),
		     o AS (
		       SELECT o.id, cu.name AS customer, o.status, o.total_cents, o.payment_method, o.payment_status,
		              dl.status AS dstatus, c.name AS courier,
		              coalesce((SELECT sum(e.amount_cents) FROM app.payment_entries e WHERE e.order_id = o.id), 0) AS received
		         FROM app.orders o CROSS JOIN r
		         JOIN app.customers cu ON cu.tenant_id = o.tenant_id AND cu.id = o.customer_id
		         LEFT JOIN app.deliveries dl ON dl.tenant_id = o.tenant_id AND dl.order_id = o.id
		         LEFT JOIN app.couriers c ON c.tenant_id = dl.tenant_id AND c.id = dl.courier_id
		        WHERE (dl.finished_at >= r.lo AND dl.finished_at < r.hi)
		           OR (o.cancelled_at >= r.lo AND o.cancelled_at < r.hi)
		           OR EXISTS (SELECT 1 FROM app.payment_entries e
		                       WHERE e.order_id = o.id AND e.recorded_at >= r.lo AND e.recorded_at < r.hi))
		SELECT id, customer, kind, total_cents, received, courier FROM (
		  SELECT o.*, CASE
		    WHEN status = 'cancelled' AND received > 0 THEN 'cancelled_with_receipt'
		    WHEN (status = 'delivery_failed' OR dstatus = 'failed') AND received > 0 THEN 'failed_with_receipt'
		    WHEN (payment_status = 'paid' OR payment_method = 'prepaid') AND received > 0 THEN 'received_on_paid'
		    WHEN payment_status = 'paid' OR payment_method = 'prepaid' THEN NULL
		    WHEN dstatus = 'delivered' AND received = 0 THEN 'delivered_without_receipt'
		    WHEN dstatus = 'delivered' AND received <> total_cents THEN 'amount_mismatch'
		  END AS kind FROM o) x
		 WHERE kind IS NOT NULL
		 ORDER BY kind, id LIMIT 500`, tz, day)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []Divergence{}
	for rows.Next() {
		var v Divergence
		if err := rows.Scan(&v.OrderID, &v.CustomerName, &v.Kind, &v.TotalCents, &v.ReceivedCents, &v.CourierName); err != nil {
			return nil, apperr.FromDB(err)
		}
		out = append(out, v)
	}
	return out, apperr.FromDB(rows.Err())
}
