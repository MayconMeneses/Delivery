// Package finance registra o dinheiro recebido pelos pedidos (M4; diretriz §12, dossiê D-07).
//
// Registrar não é processar (§2): o sistema anota quem recebeu, quanto, como e quando, e
// mostra as divergências. Lançamento confirmado não muda: corrige-se com estorno.
//
// "Recebido" de um pedido é a soma dos seus lançamentos. A situação de pagamento do pedido
// (payment_status) continua sendo a declarada na criação; as duas ficam separadas (§12).
//
// O servidor nunca recusa um recebimento só porque o valor não bate com o total ou porque o
// pedido já constava como pago: isso é um fato a mostrar como divergência. Recusa só dado
// mal formado (valor zero ou negativo, troco impossível), que o aplicativo confere antes.
package finance

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

// MaxCents é o maior valor aceito num lançamento (R$ 100.000,00), igual ao limite do banco.
const MaxCents = 10_000_000

// Methods: formas de recebimento. A forma do pedido "prepaid" não é recebimento.
var Methods = map[string]bool{"cash": true, "card": true, "pix": true}

// Payment é o que o entregador (ou a loja) informa ao receber.
type Payment struct {
	Method        string `json:"method"`
	AmountCents   int64  `json:"amount_cents"`
	TenderedCents *int64 `json:"tendered_cents,omitempty"`
}

// Validate confere o formato. As mesmas regras estão em frontend/src/lib/payment.ts.
func (p Payment) Validate() error {
	if !Methods[p.Method] {
		return apperr.New(apperr.ErrInvalid, "forma de recebimento inválida")
	}
	if p.AmountCents <= 0 || p.AmountCents > MaxCents {
		return apperr.New(apperr.ErrInvalid, "valor recebido deve ser maior que zero e até R$ 100.000,00")
	}
	if p.TenderedCents != nil {
		if p.Method != "cash" {
			return apperr.New(apperr.ErrInvalid, "valor entregue pelo cliente só vale para dinheiro")
		}
		if *p.TenderedCents < p.AmountCents || *p.TenderedCents > MaxCents {
			return apperr.New(apperr.ErrInvalid, "valor entregue pelo cliente não pode ser menor que o recebido")
		}
	}
	return nil
}

type Entry struct {
	ID            string     `json:"id"`
	OrderID       string     `json:"order_id"`
	DeliveryID    string     `json:"delivery_id,omitempty"`
	CourierID     string     `json:"courier_id,omitempty"`
	Kind          string     `json:"kind"`
	Method        string     `json:"method"`
	AmountCents   int64      `json:"amount_cents"`
	TenderedCents *int64     `json:"tendered_cents,omitempty"`
	ReversesID    string     `json:"reverses_id,omitempty"`
	ReversedBy    string     `json:"reversed_by,omitempty"`
	Reason        string     `json:"reason,omitempty"`
	RecordedBy    string     `json:"recorded_by"`
	RecordedAt    time.Time  `json:"recorded_at"`
	DeviceAt      *time.Time `json:"device_at,omitempty"`
}

const cols = `e.id, e.order_id, coalesce(e.delivery_id::text, ''), coalesce(e.courier_id::text, ''), e.kind, e.method,
	e.amount_cents, e.tendered_cents, coalesce(e.reverses_id::text, ''),
	coalesce((SELECT r.id::text FROM app.payment_entries r WHERE r.tenant_id = e.tenant_id AND r.reverses_id = e.id), ''),
	coalesce(e.reason, ''), e.recorded_by, e.recorded_at, e.device_at`

func scan(row pgx.Row) (Entry, error) {
	var e Entry
	err := row.Scan(&e.ID, &e.OrderID, &e.DeliveryID, &e.CourierID, &e.Kind, &e.Method, &e.AmountCents,
		&e.TenderedCents, &e.ReversesID, &e.ReversedBy, &e.Reason, &e.RecordedBy, &e.RecordedAt, &e.DeviceAt)
	return e, apperr.FromDB(err)
}

func get(ctx context.Context, tx pgx.Tx, id string) (Entry, error) {
	return scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM app.payment_entries e WHERE e.id = $1`, id))
}

type insert struct {
	orderID, deliveryID, courierID, kind, method, reversesID, reason, actor string
	amount                                                                  int64
	tendered                                                                *int64
	deviceAt                                                                *time.Time
}

func (in insert) exec(ctx context.Context, tx pgx.Tx, action string) (Entry, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO app.payment_entries (order_id, delivery_id, courier_id, kind, method, amount_cents,
		       tendered_cents, reverses_id, reason, recorded_by, device_at)
		VALUES ($1, nullif($2, '')::uuid, nullif($3, '')::uuid, $4, $5, $6, $7, nullif($8, '')::uuid,
		        nullif($9, ''), $10, $11)
		RETURNING id`,
		in.orderID, in.deliveryID, in.courierID, in.kind, in.method, in.amount, in.tendered, in.reversesID,
		in.reason, in.actor, in.deviceAt).Scan(&id)
	if err != nil {
		return Entry{}, apperr.FromDB(err)
	}
	e, err := get(ctx, tx, id)
	if err != nil {
		return Entry{}, err
	}
	// courier_id no registro: o aviso em tempo real chega ao entregador do dinheiro.
	return e, audit.Record(ctx, tx, in.actor, action, "payment", e.ID, nil, e)
}

// RecordOnDelivery grava o que o entregador recebeu ao concluir a entrega. Roda na mesma
// transação da conclusão, depois dela: a entrega e o entregador vêm do servidor, nunca do pedido.
func RecordOnDelivery(ctx context.Context, tx pgx.Tx, actor, orderID, deliveryID, courierID string, p Payment, deviceAt *time.Time) (Entry, error) {
	if err := p.Validate(); err != nil {
		return Entry{}, err
	}
	return insert{orderID: orderID, deliveryID: deliveryID, courierID: courierID, kind: "receipt",
		method: p.Method, amount: p.AmountCents, tendered: p.TenderedCents, actor: actor, deviceAt: deviceAt,
	}.exec(ctx, tx, "payment.received")
}

// RecordByStaff grava um recebimento informado pela loja (ex.: Pix que caiu na conta, ou
// dinheiro que o entregador recebeu e não registrou). Dinheiro de pedido já entregue conta
// no caixa do entregador da entrega.
func RecordByStaff(ctx context.Context, tx pgx.Tx, actor, orderID string, p Payment) (Entry, error) {
	if err := p.Validate(); err != nil {
		return Entry{}, err
	}
	// Ordem de travas do backend: pedido antes da entrega. Serializa lançamentos do pedido.
	if err := lockOrder(ctx, tx, orderID); err != nil {
		return Entry{}, err
	}
	var deliveryID, courierID, status string
	err := tx.QueryRow(ctx, `SELECT id::text, coalesce(courier_id::text, ''), status FROM app.deliveries WHERE order_id = $1`, orderID).
		Scan(&deliveryID, &courierID, &status)
	if err = apperr.FromDB(err); err != nil && !apperr.IsNotFound(err) {
		return Entry{}, err
	}
	if p.Method != "cash" || (status != "delivered" && status != "failed") {
		courierID = "" // só dinheiro de entrega já feita fica com o entregador
	}
	if courierID == "" {
		deliveryID = ""
	}
	return insert{orderID: orderID, deliveryID: deliveryID, courierID: courierID, kind: "receipt",
		method: p.Method, amount: p.AmountCents, tendered: p.TenderedCents, actor: actor,
	}.exec(ctx, tx, "payment.received")
}

// Reverse estorna um recebimento. O estorno tem o valor negativo e fica com o mesmo pedido,
// forma e entregador do original. Um segundo estorno do mesmo lançamento dá conflito.
func Reverse(ctx context.Context, tx pgx.Tx, actor, entryID, reason string) (Entry, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 200 {
		return Entry{}, apperr.New(apperr.ErrInvalid, "motivo do estorno é obrigatório (até 200 caracteres)")
	}
	orig, err := get(ctx, tx, entryID)
	if err != nil {
		return Entry{}, err
	}
	if orig.Kind != "receipt" {
		return Entry{}, apperr.New(apperr.ErrConflict, "estorno não pode ser estornado; registre um novo recebimento")
	}
	// Trava o pedido e relê: outro estorno pode ter entrado enquanto esperávamos.
	// (O índice único em reverses_id garante o mesmo no banco.)
	if err := lockOrder(ctx, tx, orig.OrderID); err != nil {
		return Entry{}, err
	}
	if orig, err = get(ctx, tx, entryID); err != nil {
		return Entry{}, err
	}
	if orig.ReversedBy != "" {
		return Entry{}, apperr.New(apperr.ErrConflict, "lançamento já estornado")
	}
	return insert{orderID: orig.OrderID, deliveryID: orig.DeliveryID, courierID: orig.CourierID, kind: "reversal",
		method: orig.Method, amount: -orig.AmountCents, reversesID: orig.ID, reason: reason, actor: actor,
	}.exec(ctx, tx, "payment.reversed")
}

// lockOrder trava a linha do pedido (ordem de travas do backend: pedido antes da entrega).
func lockOrder(ctx context.Context, tx pgx.Tx, orderID string) error {
	var id string
	return apperr.FromDB(tx.QueryRow(ctx, `SELECT id::text FROM app.orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&id))
}

// ListForOrder devolve os lançamentos do pedido, do mais antigo ao mais novo.
func ListForOrder(ctx context.Context, tx pgx.Tx, orderID string) ([]Entry, error) {
	rows, err := tx.Query(ctx, `SELECT `+cols+` FROM app.payment_entries e WHERE e.order_id = $1
		ORDER BY e.recorded_at, e.id LIMIT 200`, orderID)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, apperr.FromDB(rows.Err())
}

// ReceivedCents soma o que foi recebido no pedido, já descontados os estornos.
func ReceivedCents(ctx context.Context, tx pgx.Tx, orderID string) (int64, error) {
	var n int64
	err := tx.QueryRow(ctx, `SELECT coalesce(sum(amount_cents), 0) FROM app.payment_entries WHERE order_id = $1`, orderID).Scan(&n)
	return n, apperr.FromDB(err)
}
