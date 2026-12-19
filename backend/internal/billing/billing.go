// Package billing cuida da assinatura do estabelecimento no piloto (decisão D-08 de
// 2026-12-18): um plano só, cobrança manual fora do sistema, teste de 30 dias, carência de
// 7 dias e bloqueio só de pedido novo. A situação é calculada na hora pelo banco
// (app.subscription_state) e o bloqueio é um gatilho em app.orders.
//
// Quem grava pagamento e preço é o operador da plataforma (cmd/billing, papel
// delivery_migrator). A aplicação só lê: não há rota HTTP que escreva aqui.
package billing

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

const (
	StatusTrial   = "trial"
	StatusActive  = "active"
	StatusGrace   = "grace"
	StatusBlocked = "blocked"
	GraceDays     = 7
)

// Subscription é o que o painel mostra ao estabelecimento.
type Subscription struct {
	Status       string `json:"status"`
	Paid         bool   `json:"paid"`          // já houve pagamento registrado (senão, teste grátis)
	CoveredUntil string `json:"covered_until"` // último dia coberto (AAAA-MM-DD, fuso da loja)
	GraceUntil   string `json:"grace_until"`   // último dia da carência
	Today        string `json:"today"`
	DaysLeft     int    `json:"days_left"`   // dias até o fim da cobertura (negativo se já passou)
	PriceCents   *int64 `json:"price_cents"` // preço vigente do plano; nulo enquanto o dono não definir
}

// State calcula a situação do estabelecimento corrente.
func State(ctx context.Context, tx pgx.Tx) (Subscription, error) {
	var s Subscription
	var covered, grace, today time.Time
	err := tx.QueryRow(ctx, `
		SELECT st.status, st.paid, st.covered_until, st.grace_until, st.today,
		       (SELECT price_cents FROM app.plan_prices ORDER BY effective_from DESC, id DESC LIMIT 1)
		  FROM app.subscription_state() st`).Scan(&s.Status, &s.Paid, &covered, &grace, &today, &s.PriceCents)
	if err != nil {
		return Subscription{}, apperr.FromDB(err)
	}
	s.CoveredUntil, s.GraceUntil, s.Today = day(covered), day(grace), day(today)
	s.DaysLeft = int(covered.Sub(today).Hours() / 24)
	return s, nil
}

func day(t time.Time) string { return t.Format("2006-01-02") }

// ---- Operador da plataforma (só pelo cmd/billing, papel delivery_migrator) ----

// operator liga, só nesta transação, a leitura da lista de estabelecimentos.
func operator(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT set_config('app.platform_operator', 'on', true)`)
	return err
}

// asTenant põe a transação no contexto de um estabelecimento (as regras de isolamento valem).
func asTenant(ctx context.Context, tx pgx.Tx, tenantID string) error {
	_, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID)
	return err
}

// TenantReport é uma linha do relatório do operador. Uso medido, nunca guardado.
type TenantReport struct {
	TenantID       string
	Name           string
	Subscription   Subscription
	OrdersMonth    int64 // pedidos criados no mês corrente (fuso da loja)
	ActiveCouriers int64 // entregadores com ao menos uma entrega concluída no mês (regra provisória)
}

// Report lista os estabelecimentos (todos, ou só os ids pedidos) com situação e uso do mês.
func Report(ctx context.Context, tx pgx.Tx, only ...string) ([]TenantReport, error) {
	out, err := Tenants(ctx, tx, only...)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err := usage(ctx, tx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Tenants lista id e nome dos estabelecimentos (todos, ou só os ids pedidos), sem calcular nada.
func Tenants(ctx context.Context, tx pgx.Tx, only ...string) ([]TenantReport, error) {
	if err := operator(ctx, tx); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, name FROM app.tenants
		 WHERE coalesce(cardinality($1::uuid[]), 0) = 0 OR id = ANY ($1::uuid[])
		 ORDER BY name, id`, only)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	var out []TenantReport
	for rows.Next() {
		var r TenantReport
		if err := rows.Scan(&r.TenantID, &r.Name); err != nil {
			rows.Close()
			return nil, apperr.FromDB(err)
		}
		out = append(out, r)
	}
	rows.Close()
	return out, apperr.FromDB(rows.Err())
}

// usage preenche situação e uso do mês de um estabelecimento.
func usage(ctx context.Context, tx pgx.Tx, r *TenantReport) error {
	if err := asTenant(ctx, tx, r.TenantID); err != nil {
		return err
	}
	var err error
	if r.Subscription, err = State(ctx, tx); err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `
			WITH m AS (SELECT (date_trunc('month', now() AT TIME ZONE timezone) AT TIME ZONE timezone) AS lo, timezone
			             FROM app.tenants WHERE id = app.current_tenant())
			SELECT (SELECT count(*) FROM app.orders o, m WHERE o.created_at >= m.lo),
			       (SELECT count(DISTINCT d.courier_id) FROM app.deliveries d, m
			         WHERE d.status = 'delivered' AND d.finished_at >= m.lo)`).Scan(&r.OrdersMonth, &r.ActiveCouriers)
	return apperr.FromDB(err)
}

// Payment é um registro de "pago até".
type Payment struct {
	TenantID    string
	PaidUntil   time.Time
	AmountCents *int64
	ReceiptRef  string
	RecordedBy  string
}

// RecordPayment grava "pago até". O último registro vale; um erro se corrige com outro registro.
func RecordPayment(ctx context.Context, tx pgx.Tx, p Payment) (Subscription, error) {
	p.ReceiptRef, p.RecordedBy = strings.TrimSpace(p.ReceiptRef), strings.TrimSpace(p.RecordedBy)
	if p.ReceiptRef == "" || p.RecordedBy == "" {
		return Subscription{}, apperr.New(apperr.ErrInvalid, "comprovante e autor são obrigatórios")
	}
	if err := operator(ctx, tx); err != nil {
		return Subscription{}, err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app.tenants WHERE id = $1)`, p.TenantID).Scan(&exists); err != nil {
		return Subscription{}, apperr.FromDB(err)
	}
	if !exists {
		return Subscription{}, apperr.New(apperr.ErrNotFound, "estabelecimento não encontrado")
	}
	if err := asTenant(ctx, tx, p.TenantID); err != nil {
		return Subscription{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO app.subscription_payments (paid_until, amount_cents, receipt_ref, recorded_by)
		VALUES ($1, $2, $3, $4)`, p.PaidUntil, p.AmountCents, p.ReceiptRef, p.RecordedBy); err != nil {
		return Subscription{}, apperr.FromDB(err)
	}
	return State(ctx, tx)
}

// SetPrice grava o preço do plano, vigente a partir de agora (o banco impõe a hora).
func SetPrice(ctx context.Context, tx pgx.Tx, cents int64, by string) error {
	by = strings.TrimSpace(by)
	if by == "" {
		return apperr.New(apperr.ErrInvalid, "autor obrigatório")
	}
	if err := operator(ctx, tx); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO app.plan_prices (price_cents, recorded_by) VALUES ($1, $2)`, cents, by)
	return apperr.FromDB(err)
}
