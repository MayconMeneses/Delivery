package finance

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

// CourierCash é o caixa de um entregador: dinheiro recebido (com estornos), entregue à loja
// e o que ainda está com ele. Calculado sempre dos registros; nunca guardado.
type CourierCash struct {
	CourierID      string     `json:"courier_id"`
	Name           string     `json:"name"`
	ReceivedCents  int64      `json:"received_cents"`
	HandedCents    int64      `json:"handed_cents"`
	InHandCents    int64      `json:"in_hand_cents"`
	LastHandoverAt *time.Time `json:"last_handover_at"`
}

type Handover struct {
	ID            string    `json:"id"`
	CourierID     string    `json:"courier_id"`
	AmountCents   int64     `json:"amount_cents"`
	ExpectedCents int64     `json:"expected_cents"`
	Note          string    `json:"note,omitempty"`
	ReceivedBy    string    `json:"received_by"`
	ReceivedAt    time.Time `json:"received_at"`
}

const cashCols = `c.id, c.name,
	coalesce((SELECT sum(e.amount_cents) FROM app.payment_entries e
	           WHERE e.tenant_id = c.tenant_id AND e.courier_id = c.id AND e.method = 'cash'), 0) AS received,
	coalesce((SELECT sum(h.amount_cents) FROM app.cash_handovers h
	           WHERE h.tenant_id = c.tenant_id AND h.courier_id = c.id), 0) AS handed,
	(SELECT max(h.received_at) FROM app.cash_handovers h WHERE h.tenant_id = c.tenant_id AND h.courier_id = c.id) AS last_at`

func scanCash(row pgx.Row) (CourierCash, error) {
	var c CourierCash
	err := row.Scan(&c.CourierID, &c.Name, &c.ReceivedCents, &c.HandedCents, &c.LastHandoverAt)
	c.InHandCents = c.ReceivedCents - c.HandedCents
	return c, apperr.FromDB(err)
}

// Cash devolve o caixa de um entregador do estabelecimento.
func Cash(ctx context.Context, tx pgx.Tx, courierID string) (CourierCash, error) {
	return scanCash(tx.QueryRow(ctx, `SELECT `+cashCols+` FROM app.couriers c WHERE c.id = $1`, courierID))
}

// CashForUser devolve o caixa do entregador vinculado ao usuário (o próprio entregador).
func CashForUser(ctx context.Context, tx pgx.Tx, userID string) (CourierCash, error) {
	return scanCash(tx.QueryRow(ctx, `SELECT `+cashCols+` FROM app.couriers c WHERE c.user_id = $1`, userID))
}

// CashAll devolve o caixa de todos os entregadores, primeiro quem está com mais dinheiro.
func CashAll(ctx context.Context, tx pgx.Tx) ([]CourierCash, error) {
	rows, err := tx.Query(ctx, `SELECT * FROM (SELECT `+cashCols+` FROM app.couriers c) x
		ORDER BY x.received - x.handed DESC, x.name LIMIT 500`)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []CourierCash{}
	for rows.Next() {
		c, err := scanCash(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, apperr.FromDB(rows.Err())
}

// RecordHandover registra o dinheiro que o entregador entregou à loja. Trava o entregador
// (primeiro na ordem de travas do backend) para dois gerentes não registrarem a mesma
// entrega de dinheiro ao mesmo tempo com o mesmo saldo. Valor diferente do saldo exige
// observação; a diferença continua aparecendo no saldo.
func RecordHandover(ctx context.Context, tx pgx.Tx, actor, courierID string, amount int64, note string) (Handover, error) {
	note = strings.TrimSpace(note)
	if amount <= 0 || amount > MaxCents {
		return Handover{}, apperr.New(apperr.ErrInvalid, "valor entregue deve ser maior que zero e até R$ 100.000,00")
	}
	if len(note) > 200 {
		return Handover{}, apperr.New(apperr.ErrInvalid, "observação até 200 caracteres")
	}
	var id string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM app.couriers WHERE id = $1 FOR UPDATE`, courierID).Scan(&id); err != nil {
		return Handover{}, apperr.FromDB(err)
	}
	cash, err := Cash(ctx, tx, courierID)
	if err != nil {
		return Handover{}, err
	}
	if amount != cash.InHandCents && note == "" {
		return Handover{}, apperr.New(apperr.ErrInvalid,
			"valor diferente do que o entregador deveria ter (%d centavos): escreva uma observação", cash.InHandCents)
	}
	var h Handover
	err = tx.QueryRow(ctx, `
		INSERT INTO app.cash_handovers (courier_id, amount_cents, expected_cents, note, received_by)
		VALUES ($1, $2, $3, nullif($4, ''), $5)
		RETURNING id, courier_id, amount_cents, expected_cents, coalesce(note, ''), received_by, received_at`,
		courierID, amount, cash.InHandCents, note, actor).
		Scan(&h.ID, &h.CourierID, &h.AmountCents, &h.ExpectedCents, &h.Note, &h.ReceivedBy, &h.ReceivedAt)
	if err != nil {
		return Handover{}, apperr.FromDB(err)
	}
	// courier_id no registro: o entregador é avisado e vê o caixa atualizado.
	return h, audit.Record(ctx, tx, actor, "cash.handover", "cash_handover", h.ID, nil, h)
}

// Handovers devolve as últimas entregas de dinheiro do entregador, da mais nova para a mais velha.
func Handovers(ctx context.Context, tx pgx.Tx, courierID string) ([]Handover, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, courier_id, amount_cents, expected_cents, coalesce(note, ''), received_by, received_at
		  FROM app.cash_handovers WHERE courier_id = $1 ORDER BY received_at DESC, id LIMIT 50`, courierID)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []Handover{}
	for rows.Next() {
		var h Handover
		if err := rows.Scan(&h.ID, &h.CourierID, &h.AmountCents, &h.ExpectedCents, &h.Note, &h.ReceivedBy, &h.ReceivedAt); err != nil {
			return nil, apperr.FromDB(err)
		}
		out = append(out, h)
	}
	return out, apperr.FromDB(rows.Err())
}
