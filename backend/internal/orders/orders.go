// Package orders mantém pedidos. Valores em centavos (int64); o servidor recalcula os totais.
package orders

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/deliveryfees"
	"github.com/delivery/backend/internal/platform/apperr"
)

const (
	StatusReceived       = "received"
	StatusPreparing      = "preparing"
	StatusReady          = "ready"
	StatusOutForDelivery = "out_for_delivery"
	StatusDelivered      = "delivered"
	StatusDeliveryFailed = "delivery_failed"
	StatusCancelled      = "cancelled"
)

// Transições comandadas pela cozinha/atendimento. As demais vêm do módulo de entregas.
var kitchenTransitions = map[string][]string{
	StatusReceived:  {StatusPreparing, StatusReady},
	StatusPreparing: {StatusReady},
}

// CanAdvance informa se a cozinha pode mover o pedido de from para to.
func CanAdvance(from, to string) bool {
	for _, s := range kitchenTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

var paymentMethods = map[string]bool{"cash": true, "card_on_delivery": true, "pix": true, "prepaid": true}
var paymentStatuses = map[string]bool{"pending": true, "paid": true}

type Item struct {
	Description    string `json:"description"`
	Quantity       int32  `json:"quantity"`
	UnitPriceCents int64  `json:"unit_price_cents"`
}

type CreateInput struct {
	CustomerID       string `json:"customer_id"`
	AddressID        string `json:"address_id"`
	Items            []Item `json:"items"`
	DeliveryFeeCents int64  `json:"delivery_fee_cents"`
	PaymentMethod    string `json:"payment_method"`
	PaymentStatus    string `json:"payment_status"`
	Priority         int16  `json:"priority"`
	Notes            string `json:"notes"`
}

type AddressSnapshot struct {
	SourceAddressID string   `json:"source_address_id"`
	Street          string   `json:"street"`
	Number          string   `json:"number"`
	Complement      string   `json:"complement"`
	District        string   `json:"district"`
	City            string   `json:"city"`
	State           string   `json:"state"`
	PostalCode      string   `json:"postal_code"`
	Reference       string   `json:"reference"`
	Lat             *float64 `json:"lat"`
	Lng             *float64 `json:"lng"`
	Source          string   `json:"source"`
	Quality         string   `json:"quality"`
}

type Order struct {
	ID               string          `json:"id"`
	CustomerID       string          `json:"customer_id"`
	Status           string          `json:"status"`
	SubtotalCents    int64           `json:"subtotal_cents"`
	DeliveryFeeCents int64           `json:"delivery_fee_cents"`
	TotalCents       int64           `json:"total_cents"`
	PaymentMethod    string          `json:"payment_method"`
	PaymentStatus    string          `json:"payment_status"`
	Address          AddressSnapshot `json:"address"`
	Version          int32           `json:"version"`
	DeliveryID       string          `json:"delivery_id,omitempty"`
	// SuggestedFeeCents: taxa que a tabela sugeria na criação (D-13); nulo = lugar sem preço.
	SuggestedFeeCents *int64 `json:"suggested_fee_cents"`
}

// Subtotal soma os itens com verificação de overflow.
func Subtotal(items []Item) (int64, error) {
	if len(items) == 0 {
		return 0, apperr.New(apperr.ErrInvalid, "pedido precisa de ao menos um item")
	}
	var total int64
	for i, it := range items {
		if strings.TrimSpace(it.Description) == "" || it.Quantity <= 0 || it.UnitPriceCents < 0 {
			return 0, apperr.New(apperr.ErrInvalid, "item %d inválido", i+1)
		}
		if it.UnitPriceCents > 0 && int64(it.Quantity) > math.MaxInt64/it.UnitPriceCents {
			return 0, apperr.New(apperr.ErrInvalid, "valor do item %d excede o limite", i+1)
		}
		line := int64(it.Quantity) * it.UnitPriceCents
		if total > math.MaxInt64-line {
			return 0, apperr.New(apperr.ErrInvalid, "valor total excede o limite")
		}
		total += line
	}
	return total, nil
}

const cols = `id, customer_id, status, subtotal_cents, delivery_fee_cents, total_cents, payment_method, payment_status,
	addr_source_id, addr_street, addr_number, addr_complement, addr_district, addr_city, addr_state, addr_postal_code,
	addr_reference,
	CASE WHEN addr_location IS NULL THEN NULL ELSE public.ST_Y(addr_location::public.geometry) END,
	CASE WHEN addr_location IS NULL THEN NULL ELSE public.ST_X(addr_location::public.geometry) END,
	addr_source, addr_quality, version, suggested_fee_cents`

func scan(row pgx.Row) (Order, error) {
	var o Order
	a := &o.Address
	err := row.Scan(&o.ID, &o.CustomerID, &o.Status, &o.SubtotalCents, &o.DeliveryFeeCents, &o.TotalCents,
		&o.PaymentMethod, &o.PaymentStatus, &a.SourceAddressID, &a.Street, &a.Number, &a.Complement, &a.District,
		&a.City, &a.State, &a.PostalCode, &a.Reference, &a.Lat, &a.Lng, &a.Source, &a.Quality, &o.Version, &o.SuggestedFeeCents)
	return o, apperr.FromDB(err)
}

// Create registra o pedido, copia o endereço (snapshot) e abre a entrega pendente.
func Create(ctx context.Context, tx pgx.Tx, actor string, in CreateInput) (Order, error) {
	subtotal, err := Subtotal(in.Items)
	if err != nil {
		return Order{}, err
	}
	if in.DeliveryFeeCents < 0 || in.DeliveryFeeCents > math.MaxInt64-subtotal {
		return Order{}, apperr.New(apperr.ErrInvalid, "taxa de entrega inválida")
	}
	if in.PaymentStatus == "" {
		in.PaymentStatus = "pending"
	}
	if !paymentMethods[in.PaymentMethod] || !paymentStatuses[in.PaymentStatus] {
		return Order{}, apperr.New(apperr.ErrInvalid, "forma ou situação de pagamento inválida")
	}

	o, err := scan(tx.QueryRow(ctx, `
		INSERT INTO app.orders (customer_id, subtotal_cents, delivery_fee_cents, total_cents, payment_method,
		  payment_status, priority, notes, addr_source_id, addr_street, addr_number, addr_complement, addr_district,
		  addr_city, addr_state, addr_postal_code, addr_reference, addr_location, addr_source, addr_quality,
		  suggested_fee_cents)
		SELECT a.customer_id, $3::bigint, $4::bigint, $3::bigint + $4::bigint, $5, $6, $7::smallint, $8, a.id, a.street, a.number, a.complement, a.district,
		       a.city, a.state, a.postal_code, a.reference, a.location, a.source, a.quality,
		       (SELECT f.fee_cents FROM app.delivery_fees f WHERE `+deliveryfees.Match+`)
		  FROM app.customer_addresses a
		 WHERE a.id = $2 AND a.customer_id = $1 AND a.archived_at IS NULL
		RETURNING `+cols,
		in.CustomerID, in.AddressID, subtotal, in.DeliveryFeeCents, in.PaymentMethod, in.PaymentStatus, in.Priority, in.Notes))
	if apperr.IsNotFound(err) {
		return Order{}, apperr.New(apperr.ErrNotFound, "endereço não encontrado para este cliente")
	}
	if err != nil {
		return Order{}, err
	}
	for i, it := range in.Items {
		if _, err := tx.Exec(ctx, `
			INSERT INTO app.order_items (order_id, position, description, quantity, unit_price_cents)
			VALUES ($1, $2, $3, $4, $5)`, o.ID, i+1, strings.TrimSpace(it.Description), it.Quantity, it.UnitPriceCents); err != nil {
			return Order{}, apperr.FromDB(err)
		}
	}
	d, err := deliveries.CreateForOrder(ctx, tx, o.ID)
	if err != nil {
		return Order{}, err
	}
	o.DeliveryID = d.ID
	return o, audit.Record(ctx, tx, actor, "order.created", "order", o.ID, nil, o)
}

// Get busca um pedido do tenant corrente.
func Get(ctx context.Context, tx pgx.Tx, id string) (Order, error) {
	o, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM app.orders WHERE id = $1`, id))
	if err != nil {
		return Order{}, err
	}
	err = tx.QueryRow(ctx, `SELECT id FROM app.deliveries WHERE order_id = $1`, id).Scan(&o.DeliveryID)
	return o, apperr.FromDB(err)
}

// Advance move o pedido na preparação (recebido -> preparando -> pronto).
func Advance(ctx context.Context, tx pgx.Tx, actor, id, to string, expectedVersion int32) (Order, error) {
	var from string
	var version int32
	if err := tx.QueryRow(ctx, `SELECT status, version FROM app.orders WHERE id = $1 FOR UPDATE`, id).Scan(&from, &version); err != nil {
		return Order{}, apperr.FromDB(err)
	}
	if version != expectedVersion {
		return Order{}, apperr.New(apperr.ErrConflict, "pedido mudou (versão atual %d)", version)
	}
	if !CanAdvance(from, to) {
		return Order{}, apperr.New(apperr.ErrConflict, "transição %s -> %s não permitida", from, to)
	}
	o, err := scan(tx.QueryRow(ctx, `
		UPDATE app.orders SET status = $2, version = version + 1, updated_at = now(),
		       ready_at = CASE WHEN $2 = 'ready' THEN now() ELSE ready_at END
		 WHERE id = $1 RETURNING `+cols, id, to))
	if err != nil {
		return Order{}, err
	}
	return o, audit.Record(ctx, tx, actor, "order.status_changed", "order", id, map[string]string{"status": from}, map[string]string{"status": to})
}

// Cancel cancela o pedido preservando histórico (invariante 6). Recusa se a entrega já foi coletada.
func Cancel(ctx context.Context, tx pgx.Tx, actor, id, reason string, expectedVersion int32) (Order, error) {
	if strings.TrimSpace(reason) == "" {
		return Order{}, apperr.New(apperr.ErrInvalid, "motivo do cancelamento é obrigatório")
	}
	var from string
	var version int32
	if err := tx.QueryRow(ctx, `SELECT status, version FROM app.orders WHERE id = $1 FOR UPDATE`, id).Scan(&from, &version); err != nil {
		return Order{}, apperr.FromDB(err)
	}
	if version != expectedVersion {
		return Order{}, apperr.New(apperr.ErrConflict, "pedido mudou (versão atual %d)", version)
	}
	switch from {
	case StatusReceived, StatusPreparing, StatusReady:
	default:
		return Order{}, apperr.New(apperr.ErrConflict, "pedido em %s não pode ser cancelado", from)
	}
	if err := deliveries.CancelForOrder(ctx, tx, actor, id); err != nil {
		return Order{}, err
	}
	o, err := scan(tx.QueryRow(ctx, `
		UPDATE app.orders SET status = 'cancelled', cancelled_at = now(), cancel_reason = $2,
		       version = version + 1, updated_at = now()
		 WHERE id = $1 RETURNING `+cols, id, reason))
	if err != nil {
		return Order{}, err
	}
	return o, audit.Record(ctx, tx, actor, "order.cancelled", "order", id, map[string]string{"status": from}, map[string]string{"reason": reason})
}

// BoardItem é uma linha do painel de despacho: pedido mais a situação da entrega.
type BoardItem struct {
	Order
	Contents
	DeliveryStatus  string `json:"delivery_status"`
	DeliveryVersion int32  `json:"delivery_version"`
	CourierID       string `json:"courier_id,omitempty"`
	CustomerName    string `json:"customer_name"`
}

// ListActive devolve os pedidos em aberto do tenant (painel), por prioridade e chegada.
func ListActive(ctx context.Context, tx pgx.Tx, limit int) ([]BoardItem, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := tx.Query(ctx, `
		SELECT o.*, d.id, d.status, d.version, coalesce(d.courier_id::text, ''),
		       (SELECT c.name FROM app.customers c WHERE c.id = o.customer_id)
		  FROM (SELECT `+cols+`, id AS oid, priority AS opri, created_at AS ocreated
		          FROM app.orders
		         WHERE status IN ('received', 'preparing', 'ready', 'out_for_delivery', 'delivery_failed')) o
		  JOIN app.deliveries d ON d.order_id = o.oid
		 ORDER BY o.opri DESC, o.ocreated
		 LIMIT $1`, limit)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []BoardItem{}
	for rows.Next() {
		var b BoardItem
		o := &b.Order
		a := &o.Address
		var oid string
		var pri int16
		var created time.Time
		if err := rows.Scan(&o.ID, &o.CustomerID, &o.Status, &o.SubtotalCents, &o.DeliveryFeeCents, &o.TotalCents,
			&o.PaymentMethod, &o.PaymentStatus, &a.SourceAddressID, &a.Street, &a.Number, &a.Complement, &a.District,
			&a.City, &a.State, &a.PostalCode, &a.Reference, &a.Lat, &a.Lng, &a.Source, &a.Quality, &o.Version, &o.SuggestedFeeCents,
			&oid, &pri, &created, &o.DeliveryID, &b.DeliveryStatus, &b.DeliveryVersion, &b.CourierID, &b.CustomerName); err != nil {
			return nil, apperr.FromDB(err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.FromDB(err)
	}
	rows.Close() // a conexão da transação só aceita a próxima consulta com esta encerrada
	ids := make([]string, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	contents, err := ListContents(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Contents = contents[out[i].ID]
	}
	return out, nil
}
