package scenarios

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/billing"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/finance"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/db"
	"github.com/delivery/backend/internal/platform/ids"
)

// operatorTx roda fn como o operador da plataforma (papel delivery_migrator, como o cmd/billing).
func operatorTx(t *testing.T, fn func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()
	ctx := context.Background()
	if err := pgx.BeginFunc(ctx, migratorConn(t), func(tx pgx.Tx) error { return fn(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
}

// tenantAdmin muda dados do próprio tenant que a aplicação não pode mudar (só para o teste).
func tenantAdmin(t *testing.T, tenantID, sql string, args ...any) {
	t.Helper()
	operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, sql, args...)
		if err == nil && tag.RowsAffected() != 1 {
			t.Fatalf("esperava 1 linha: %s", sql)
		}
		return err
	})
}

// Assinatura do estabelecimento (D-08 de 2026-12-18).
func TestHTTPSubscription(t *testing.T) {
	f := newFixture(t, "http-assinatura")
	srv := newAPI(t, nil)
	owner, courier := newClient(t, srv), newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login do dono")
	expect(t, courier.login(f.courierEmailA, testPassword), 200, "login do entregador")

	state := func() billing.Subscription {
		t.Helper()
		var s billing.Subscription
		r := owner.do("GET", "/api/v1/subscription", nil, "", nil)
		expect(t, r, 200, "situação")
		r.json(t, &s)
		return s
	}
	date := func(s string) time.Time {
		t.Helper()
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	body := map[string]any{"customer_id": f.customer.ID, "address_id": f.address.ID, "payment_method": "pix",
		"items": []map[string]any{{"description": "Marmita", "quantity": 1, "unit_price_cents": 1500}}}
	create := func(key string) resp { return owner.do("POST", "/api/v1/orders", body, key, nil) }
	setTrial := func(d time.Time) { tenantAdmin(t, f.tenantID, `UPDATE app.tenants SET trial_until = $1`, d) }

	s := state()
	today := date(s.Today)

	t.Run("estabelecimento novo: 30 dias de teste", func(t *testing.T) {
		if s.Status != "trial" || s.Paid || s.DaysLeft != 30 || s.CoveredUntil != today.AddDate(0, 0, 30).Format("2006-01-02") ||
			s.GraceUntil != today.AddDate(0, 0, 37).Format("2006-01-02") {
			t.Fatalf("situação inicial: %+v", s)
		}
		expect(t, courier.do("GET", "/api/v1/subscription", nil, "", nil), 403, "entregador")
	})

	t.Run("o estabelecimento não muda a própria assinatura", func(t *testing.T) {
		for _, q := range []string{
			`INSERT INTO app.subscription_payments (paid_until, receipt_ref, recorded_by) VALUES ('2099-12-31', 'x', 'x')`,
			`UPDATE app.tenants SET trial_until = '2099-12-31'`,
			`INSERT INTO app.plan_prices (price_cents, recorded_by) VALUES (0, 'x')`,
		} {
			err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, q); return err })
			if err == nil || !strings.Contains(err.Error(), "42501") {
				t.Fatalf("a aplicação conseguiu (%v): %s", err, q)
			}
		}
		// Estabelecimento criado pela aplicação com teste "eterno": o banco impõe os 30 dias.
		id := ids.New()
		var until time.Time
		if err := in(t, db.Scope{TenantID: id}, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `INSERT INTO app.tenants (id, name, trial_until) VALUES ($1, 'Teste prazo', '2099-12-31') RETURNING trial_until`, id).Scan(&until)
		}); err != nil {
			t.Fatal(err)
		}
		if until.Year() == 2099 {
			t.Fatal("teste grátis escolhido por quem cria o estabelecimento")
		}
	})

	t.Run("carência: último dia ainda cria pedido; no dia seguinte, bloqueia só pedido novo", func(t *testing.T) {
		before := create(ids.New()) // criado ainda no teste, vai terminar depois do bloqueio
		expect(t, before, 201, "pedido antes do bloqueio")
		var o orders.Order
		before.json(t, &o)
		retryKey := ids.New()
		expect(t, create(retryKey), 201, "pedido que será repetido depois")

		setTrial(today.AddDate(0, 0, -7))
		if g := state(); g.Status != "grace" || g.GraceUntil != s.Today {
			t.Fatalf("último dia da carência: %+v", g)
		}
		expect(t, create(ids.New()), 201, "pedido no último dia da carência")

		setTrial(today.AddDate(0, 0, -8))
		if b := state(); b.Status != "blocked" {
			t.Fatalf("depois da carência: %+v", b)
		}
		r := create(ids.New())
		expect(t, r, 402, "pedido novo bloqueado")
		if r.code(t) != "subscription_blocked" {
			t.Fatalf("código: %s", r.body)
		}
		expect(t, create(retryKey), 201, "repetir pedido já aceito devolve a resposta original")

		// O que está em andamento termina: preparo, entrega, recebimento e prestação de contas.
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := orders.Advance(ctx, tx, f.ownerID, o.ID, "ready", o.Version); err != nil {
				return err
			}
			d, err := deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, f.courierA.ID, 1)
			if err != nil {
				return err
			}
			for _, step := range []func(context.Context, pgx.Tx, string, string, int32) (deliveries.Delivery, error){
				deliveries.PickUp, deliveries.Depart, deliveries.Complete,
			} {
				if d, err = step(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
					return err
				}
			}
			if _, err = finance.RecordOnDelivery(ctx, tx, f.courierUA, d.OrderID, d.ID, f.courierA.ID,
				finance.Payment{Method: "cash", AmountCents: 1500}, nil); err != nil {
				return err
			}
			_, err = finance.RecordHandover(ctx, tx, f.ownerID, f.courierA.ID, 1500, "")
			return err
		})
		expect(t, owner.do("GET", "/api/v1/orders", nil, "", nil), 200, "consulta continua")
		expect(t, owner.do("GET", "/api/v1/finance/daily", nil, "", nil), 200, "fechamento continua")
	})

	t.Run("pagamento registrado pelo operador libera na hora; o último registro vale", func(t *testing.T) {
		pay := func(until time.Time) billing.Subscription {
			var st billing.Subscription
			operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
				var err error
				st, err = billing.RecordPayment(ctx, tx, billing.Payment{TenantID: f.tenantID, PaidUntil: until, ReceiptRef: "Pix E2E-TESTE", RecordedBy: "Operador Teste"})
				return err
			})
			return st
		}
		if p := pay(today.AddDate(0, 1, 0)); p.Status != "active" || !p.Paid {
			t.Fatalf("depois de pagar: %+v", p)
		}
		expect(t, create(ids.New()), 201, "pedido novo logo depois do pagamento")
		if p := state(); p.Status != "active" || p.CoveredUntil != today.AddDate(0, 1, 0).Format("2006-01-02") {
			t.Fatalf("painel depois de pagar: %+v", p)
		}
		// Data digitada errada: o operador registra de novo e o novo registro vale.
		if p := pay(today.AddDate(0, 0, -8)); p.Status != "blocked" {
			t.Fatalf("correção para data vencida: %+v", p)
		}
		expect(t, create(ids.New()), 402, "bloqueia de novo depois da correção")
		pay(today)
		expect(t, create(ids.New()), 201, "pago até hoje: hoje ainda vale")
		operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
			_, err := billing.RecordPayment(ctx, tx, billing.Payment{TenantID: f.tenantID, PaidUntil: today, ReceiptRef: " ", RecordedBy: "x"})
			if err == nil {
				t.Fatal("pagamento sem comprovante aceito")
			}
			_, err = billing.RecordPayment(ctx, tx, billing.Payment{TenantID: ids.New(), PaidUntil: today, ReceiptRef: "x", RecordedBy: "x"})
			if err == nil {
				t.Fatal("pagamento para estabelecimento inexistente aceito")
			}
			return nil
		})
	})

	t.Run("dia contado no fuso do estabelecimento", func(t *testing.T) {
		// Kiritimati (UTC+14) está sempre num dia depois de Pago Pago (UTC-11). Coberto até
		// 8 dias antes de "hoje em Kiritimati": lá já bloqueou; em Pago Pago ainda é carência.
		var kiri time.Time
		operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT (now() AT TIME ZONE 'Pacific/Kiritimati')::date`).Scan(&kiri)
		})
		operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
			_, err := billing.RecordPayment(ctx, tx, billing.Payment{TenantID: f.tenantID, PaidUntil: kiri.AddDate(0, 0, -8), ReceiptRef: "x", RecordedBy: "x"})
			return err
		})
		tenantAdmin(t, f.tenantID, `UPDATE app.tenants SET timezone = 'Pacific/Kiritimati'`)
		if st := state(); st.Status != "blocked" || st.Today != kiri.Format("2006-01-02") {
			t.Fatalf("Kiritimati: %+v", st)
		}
		tenantAdmin(t, f.tenantID, `UPDATE app.tenants SET timezone = 'Pacific/Pago_Pago'`)
		if st := state(); st.Status != "grace" {
			t.Fatalf("Pago Pago: %+v", st)
		}
		expect(t, create(ids.New()), 201, "Pago Pago ainda na carência")
		tenantAdmin(t, f.tenantID, `UPDATE app.tenants SET timezone = 'America/Sao_Paulo'`)
	})

	t.Run("relatório do operador e isolamento", func(t *testing.T) {
		g := newFixture(t, "http-assinatura-outro")
		alien := newClient(t, srv)
		expect(t, alien.login(g.ownerEmail, testPassword), 200, "login do outro dono")
		var other billing.Subscription
		r := alien.do("GET", "/api/v1/subscription", nil, "", nil)
		expect(t, r, 200, "situação do outro")
		r.json(t, &other)
		if other.Status != "trial" || other.Paid {
			t.Fatalf("pagamento de um estabelecimento vazou para outro: %+v", other)
		}
		var rows []billing.TenantReport
		operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			rows, err = billing.Report(ctx, tx, f.tenantID, g.tenantID)
			return err
		})
		found := false
		for _, row := range rows {
			if row.TenantID == f.tenantID {
				found = true
				if row.OrdersMonth < 5 || row.ActiveCouriers < 1 || !row.Subscription.Paid {
					t.Fatalf("relatório: %+v", row)
				}
			}
		}
		if !found || len(rows) != 2 {
			t.Fatalf("relatório filtrado: %+v", rows)
		}
		// Preço do plano: o operador grava, o painel mostra; sem a marca, nem o operador grava.
		operatorTx(t, func(ctx context.Context, tx pgx.Tx) error { return billing.SetPrice(ctx, tx, 9990, "Operador Teste") })
		if p := state(); p.PriceCents == nil || *p.PriceCents != 9990 {
			t.Fatalf("preço no painel: %+v", p)
		}
		var priceErr error
		operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
			_, priceErr = tx.Exec(ctx, `SAVEPOINT s; INSERT INTO app.plan_prices (price_cents, recorded_by) VALUES (1, 'x')`)
			_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`)
			return nil
		})
		if priceErr == nil || !strings.Contains(priceErr.Error(), "42501") {
			t.Fatalf("operador gravou preço sem a marca: %v", priceErr)
		}
		// Sem filtro, a lista traz todos (inclusive estes dois).
		var all []billing.TenantReport
		operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			all, err = billing.Tenants(ctx, tx)
			return err
		})
		seen := map[string]bool{}
		for _, row := range all {
			seen[row.TenantID] = true
		}
		if !seen[f.tenantID] || !seen[g.tenantID] {
			t.Fatalf("lista sem filtro não trouxe os estabelecimentos (%d linhas)", len(all))
		}
		// Sem a marca do operador, o mesmo papel não lista ninguém.
		var n int
		operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM app.tenants`).Scan(&n)
		})
		if n != 0 {
			t.Fatalf("operador sem a marca viu %d estabelecimentos", n)
		}
	})
}
