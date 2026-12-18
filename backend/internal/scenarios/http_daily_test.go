package scenarios

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/finance"
	"github.com/delivery/backend/internal/orders"
)

// Fechamento do dia (M4, financeiro, parte 3c).
func TestHTTPDailyReport(t *testing.T) {
	f := newFixture(t, "http-daily")
	srv := newAPI(t, nil)
	owner := newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login do dono")
	daily := func(q string) finance.Daily {
		t.Helper()
		var d finance.Daily
		r := owner.do("GET", "/api/v1/finance/daily"+q, nil, "", nil)
		expect(t, r, 200, "fechamento "+q)
		r.json(t, &d)
		return d
	}
	total := func(orderID string) int64 {
		var v int64
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT total_cents FROM app.orders WHERE id = $1`, orderID).Scan(&v)
		})
		return v
	}

	noReceipt := deliveredWith(t, f, f.courierA.ID, f.courierUA, nil)
	wrong := deliveredWith(t, f, f.courierA.ID, f.courierUA, &finance.Payment{Method: "cash", AmountCents: 1})
	right := deliveredWith(t, f, f.courierB.ID, f.courierUB, &finance.Payment{Method: "card", AmountCents: total(noReceipt.OrderID)})
	var cancelled, prepaid, early orders.Order
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if cancelled, err = newOrder(ctx, tx, f, f.address.ID); err != nil {
			return err
		}
		if _, err = finance.RecordByStaff(ctx, tx, f.ownerID, cancelled.ID, finance.Payment{Method: "pix", AmountCents: 500}); err != nil {
			return err
		}
		if _, err = orders.Cancel(ctx, tx, f.ownerID, cancelled.ID, "cliente desistiu", cancelled.Version); err != nil {
			return err
		}
		if prepaid, err = orders.Create(ctx, tx, f.ownerID, orders.CreateInput{CustomerID: f.customer.ID, AddressID: f.address.ID,
			PaymentMethod: "prepaid", PaymentStatus: "paid", Items: []orders.Item{{Description: "Marmita", Quantity: 1, UnitPriceCents: 1000}}}); err != nil {
			return err
		}
		if _, err = finance.RecordByStaff(ctx, tx, f.ownerID, prepaid.ID, finance.Payment{Method: "pix", AmountCents: 1000}); err != nil {
			return err
		}
		// Pix parcial antes da entrega: pedido em aberto não é divergência.
		if early, err = newOrder(ctx, tx, f, f.address.ID); err != nil {
			return err
		}
		_, err = finance.RecordByStaff(ctx, tx, f.ownerID, early.ID, finance.Payment{Method: "pix", AmountCents: 300})
		return err
	})

	t.Run("totais e divergências de hoje", func(t *testing.T) {
		d := daily("")
		if d.Timezone != "America/Sao_Paulo" {
			t.Fatalf("fuso: %q", d.Timezone)
		}
		want := map[string]int64{"cash": 1, "card": total(noReceipt.OrderID), "pix": 1800}
		for m, v := range want {
			if d.ByMethod[m] != v {
				t.Fatalf("por forma %s: %d, esperado %d (%+v)", m, d.ByMethod[m], v, d.ByMethod)
			}
		}
		if d.NetCents != d.ReceiptsCents+d.ReversalsCents || d.ReceiptsCents != 1+want["card"]+1800 {
			t.Fatalf("totais: %+v", d)
		}
		got := map[string]string{}
		for _, v := range d.Divergences {
			got[v.OrderID] = v.Kind
		}
		expectKinds := map[string]string{
			noReceipt.OrderID: finance.DivDeliveredNoReceipt,
			wrong.OrderID:     finance.DivAmountMismatch,
			cancelled.ID:      finance.DivCancelledWithReceipt,
			prepaid.ID:        finance.DivReceivedOnPaid,
		}
		for id, k := range expectKinds {
			if got[id] != k {
				t.Fatalf("pedido %s: divergência %q, esperado %q (todas: %+v)", id, got[id], k, d.Divergences)
			}
		}
		for _, id := range []string{right.OrderID, early.ID} {
			if k, ok := got[id]; ok {
				t.Fatalf("pedido certo apareceu como %q", k)
			}
		}
		if len(d.Divergences) != len(expectKinds) {
			t.Fatalf("divergências a mais: %+v", d.Divergences)
		}
		for _, v := range d.Divergences {
			if v.OrderID == wrong.OrderID && (v.CourierName == nil || v.ReceivedCents != 1) {
				t.Fatalf("divergência sem entregador ou valor: %+v", v)
			}
		}
	})

	t.Run("dia pelo fuso do estabelecimento e pela hora do servidor, não do aparelho", func(t *testing.T) {
		// 02:30 UTC do dia 10 = 23:30 do dia 9 em São Paulo; o aparelho disse dia 10, meio-dia.
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `
				INSERT INTO app.payment_entries (order_id, kind, method, amount_cents, recorded_by, recorded_at, device_at)
				VALUES ($1, 'receipt', 'card', 4321, $2, '2026-03-10T02:30:00Z', '2026-03-10T12:00:00Z')`, early.ID, f.ownerID)
			return err
		})
		if d := daily("?date=2026-03-09"); d.ByMethod["card"] != 4321 || d.Date != "2026-03-09" {
			t.Fatalf("dia 9 deveria ter o cartão de 23:30: %+v", d)
		}
		if d := daily("?date=2026-03-10"); d.ByMethod["card"] != 0 {
			t.Fatalf("dia 10 não deveria ter nada: %+v", d)
		}
	})

	t.Run("dinheiro entregue no dia", func(t *testing.T) {
		before := daily("").HandedCents
		expect(t, owner.do("POST", "/api/v1/couriers/"+f.courierA.ID+"/cash-handovers",
			map[string]any{"amount_cents": 1, "note": ""}, "daily-handover-1", nil), 201, "entrega de dinheiro")
		if got := daily("").HandedCents; got != before+1 {
			t.Fatalf("entregue no dia: %d, esperado %d", got, before+1)
		}
	})

	t.Run("data inválida, permissões e outro estabelecimento", func(t *testing.T) {
		expect(t, owner.do("GET", "/api/v1/finance/daily?date=2026-13-01", nil, "", nil), 422, "mês 13")
		expect(t, owner.do("GET", "/api/v1/finance/daily?date=ontem", nil, "", nil), 422, "texto")
		disp := newClient(t, srv)
		expect(t, disp.login(addStaff(t, f, "dispatcher"), testPassword), 200, "login despachante")
		expect(t, disp.do("GET", "/api/v1/finance/daily", nil, "", nil), 403, "despachante")
		aud := newClient(t, srv)
		expect(t, aud.login(addStaff(t, f, "auditor"), testPassword), 200, "login auditor")
		expect(t, aud.do("GET", "/api/v1/finance/daily", nil, "", nil), 200, "auditor lê")
		g := newFixture(t, "http-daily-outro")
		alien := newClient(t, srv)
		expect(t, alien.login(g.ownerEmail, testPassword), 200, "login do outro dono")
		var d finance.Daily
		r := alien.do("GET", "/api/v1/finance/daily", nil, "", nil)
		expect(t, r, 200, "outro estabelecimento")
		r.json(t, &d)
		if d.ReceiptsCents != 0 || len(d.Divergences) != 0 {
			t.Fatalf("outro estabelecimento viu dados alheios: %+v", d)
		}
	})
}
