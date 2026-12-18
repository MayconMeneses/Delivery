package scenarios

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/finance"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/ids"
)

// failedWith leva um pedido até a rua com o entregador indicado e registra o insucesso.
func failedWith(t *testing.T, f fixture, courierID, courierUser string) deliveries.Delivery {
	t.Helper()
	var d deliveries.Delivery
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		o, err := newOrder(ctx, tx, f, f.address.ID)
		if err != nil {
			return err
		}
		if _, err = orders.Advance(ctx, tx, f.ownerID, o.ID, "ready", o.Version); err != nil {
			return err
		}
		if d, err = deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, courierID, 1); err != nil {
			return err
		}
		if d, err = deliveries.PickUp(ctx, tx, courierUser, d.ID, d.Version); err != nil {
			return err
		}
		if d, err = deliveries.Depart(ctx, tx, courierUser, d.ID, d.Version); err != nil {
			return err
		}
		d, err = deliveries.Fail(ctx, tx, courierUser, d.ID, d.Version, "cliente ausente")
		return err
	})
	return d
}

// Pagamento do entregador (M4, financeiro; decisão D-07 de 2026-12-18).
func TestHTTPCourierPay(t *testing.T) {
	f := newFixture(t, "http-pay")
	srv := newAPI(t, nil)
	owner, courierA, courierB := newClient(t, srv), newClient(t, srv), newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login do dono")
	expect(t, courierA.login(f.courierEmailA, testPassword), 200, "login do entregador A")
	expect(t, courierB.login(strings.Replace(f.courierEmailA, "courier0-", "courier1-", 1), testPassword), 200, "login do entregador B")

	report := func(c *client, path string) finance.PayReport {
		t.Helper()
		var r finance.PayReport
		resp := c.do("GET", path, nil, "", nil)
		expect(t, resp, 200, path)
		resp.json(t, &r)
		return r
	}
	row := func(r finance.PayReport, courierID string) finance.CourierPay {
		for _, c := range r.Couriers {
			if c.CourierID == courierID {
				return c
			}
		}
		return finance.CourierPay{}
	}
	rule := func(kind string, per, daily int64) resp {
		return owner.do("POST", "/api/v1/finance/courier-pay/rules",
			map[string]any{"kind": kind, "per_delivery_cents": per, "daily_cents": daily}, ids.New(), nil)
	}
	const panel = "/api/v1/finance/courier-pay"

	t.Run("regra vale só daqui em diante", func(t *testing.T) {
		deliveredWith(t, f, f.courierA.ID, f.courierUA, nil) // sem regra: conta, mas não calcula
		if a := row(report(owner, panel), f.courierA.ID); a.Deliveries != 1 || a.TotalCents != 0 {
			t.Fatalf("sem regra: %+v", a)
		}
		expect(t, rule("per_delivery", 500, 0), 201, "regra por entrega")
		deliveredWith(t, f, f.courierA.ID, f.courierUA, nil)
		deliveredWith(t, f, f.courierA.ID, f.courierUA, nil)
		expect(t, rule("daily_plus_per_delivery", 300, 700), 201, "regra diária + entrega")
		deliveredWith(t, f, f.courierA.ID, f.courierUA, nil)
		deliveredWith(t, f, f.courierB.ID, f.courierUB, nil)
		r := report(owner, panel)
		// A: 2 × 500 (regra antiga continua valendo para elas) + 1 × 300; a diária segue a regra
		// da primeira entrega do dia, que foi sem cálculo.
		if a := row(r, f.courierA.ID); a.Deliveries != 4 || a.PerDeliveryCents != 1300 || a.Days != 1 || a.DailyCents != 0 || a.TotalCents != 1300 {
			t.Fatalf("A: %+v", a)
		}
		if b := row(r, f.courierB.ID); b.Deliveries != 1 || b.PerDeliveryCents != 300 || b.DailyCents != 700 || b.TotalCents != 1000 {
			t.Fatalf("B: %+v", b)
		}
		var rules []finance.PayRule
		resp := owner.do("GET", panel+"/rules", nil, "", nil)
		expect(t, resp, 200, "regras")
		resp.json(t, &rules)
		if len(rules) != 2 || rules[0].Kind != "daily_plus_per_delivery" {
			t.Fatalf("regras: %+v", rules)
		}
	})

	t.Run("regra inválida e início sempre pela hora do servidor", func(t *testing.T) {
		expect(t, rule("per_delivery", 500, 100), 422, "por entrega com diária")
		expect(t, rule("daily_plus_per_delivery", 0, 700), 422, "diária sem valor por entrega")
		expect(t, rule("none", 1, 0), 422, "sem cálculo com valor")
		expect(t, rule("per_delivery", 100001, 0), 422, "acima do limite")
		expect(t, rule("bonus", 1, 0), 422, "forma desconhecida")
		var eff string
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				INSERT INTO app.courier_pay_rules (kind, per_delivery_cents, daily_cents, effective_from, created_by)
				VALUES ('per_delivery', 1, 0, '2020-01-01T00:00:00Z', $1)
				RETURNING to_char(effective_from AT TIME ZONE 'UTC', 'YYYY')`, f.ownerID).Scan(&eff)
		})
		if eff == "2020" {
			t.Fatal("regra retroativa aceita: o banco gravou a data enviada")
		}
		expect(t, rule("daily_plus_per_delivery", 300, 700), 201, "volta a regra do teste")
	})

	t.Run("viagem sem sucesso: não paga até o gerente decidir, e um pagamento ativo por vez", func(t *testing.T) {
		failed := failedWith(t, f, f.courierA.ID, f.courierUA)
		r := report(owner, panel)
		var trip *finance.FailedTrip
		for i := range r.FailedTrips {
			if r.FailedTrips[i].DeliveryID == failed.ID {
				trip = &r.FailedTrips[i]
			}
		}
		if trip == nil || trip.PaidCents != 0 || trip.AdjustmentID != nil || trip.FailureReason == "" {
			t.Fatalf("viagem sem sucesso: %+v", r.FailedTrips)
		}
		if a := row(r, f.courierA.ID); a.TotalCents != 1300 || a.Deliveries != 4 {
			t.Fatalf("insucesso entrou no pagamento sem decisão: %+v", a)
		}
		pay := func(deliveryID string, amount int64, reason string) resp {
			return owner.do("POST", "/api/v1/deliveries/"+deliveryID+"/trip-pay",
				map[string]any{"amount_cents": amount, "reason": reason}, ids.New(), nil)
		}
		delivered := deliveredWith(t, f, f.courierB.ID, f.courierUB, nil)
		expect(t, pay(delivered.ID, 400, "x"), 422, "pagar viagem de entrega concluída")
		expect(t, pay(failed.ID, 400, "  "), 422, "sem motivo")
		expect(t, pay(failed.ID, 0, "ida até a zona rural"), 422, "valor zero")
		resp := pay(failed.ID, 400, "ida até a zona rural")
		expect(t, resp, 201, "pagar a viagem")
		var adj finance.PayAdjustment
		resp.json(t, &adj)
		if adj.CourierID != f.courierA.ID || adj.AmountCents != 400 {
			t.Fatalf("ajuste: %+v", adj)
		}
		expect(t, pay(failed.ID, 400, "de novo"), 409, "pagar a mesma viagem duas vezes")
		if a := row(report(owner, panel), f.courierA.ID); a.AdjustmentsCents != 400 || a.TotalCents != 1700 {
			t.Fatalf("com a viagem paga: %+v", a)
		}
		rev := owner.do("POST", "/api/v1/courier-pay-adjustments/"+adj.ID+"/reverse", map[string]any{"reason": "lançado por engano"}, ids.New(), nil)
		expect(t, rev, 201, "estornar")
		var reversal finance.PayAdjustment
		rev.json(t, &reversal)
		expect(t, owner.do("POST", "/api/v1/courier-pay-adjustments/"+adj.ID+"/reverse", map[string]any{"reason": "de novo"}, ids.New(), nil), 409, "segundo estorno")
		expect(t, owner.do("POST", "/api/v1/courier-pay-adjustments/"+reversal.ID+"/reverse", map[string]any{"reason": "x"}, ids.New(), nil), 409, "estorno de estorno")
		r = report(owner, panel)
		if a := row(r, f.courierA.ID); a.AdjustmentsCents != 0 || a.TotalCents != 1300 {
			t.Fatalf("depois do estorno: %+v", a)
		}
		for _, v := range r.FailedTrips {
			if v.DeliveryID == failed.ID && (!v.Reversed || v.AdjustmentID != nil) {
				t.Fatalf("viagem estornada: %+v", v)
			}
		}
		// Estornou porque errou o valor: paga de novo com o valor certo (dono, 2026-12-18).
		again := pay(failed.ID, 500, "valor certo da ida à zona rural")
		expect(t, again, 201, "pagar de novo depois do estorno")
		var adj2 finance.PayAdjustment
		again.json(t, &adj2)
		expect(t, pay(failed.ID, 500, "de novo"), 409, "dois pagamentos ativos da mesma viagem")
		if a := row(report(owner, panel), f.courierA.ID); a.AdjustmentsCents != 500 || a.TotalCents != 1800 {
			t.Fatalf("depois de pagar de novo: %+v", a)
		}
		expect(t, owner.do("POST", "/api/v1/courier-pay-adjustments/"+adj2.ID+"/reverse", map[string]any{"reason": "viagem não aconteceu"}, ids.New(), nil), 201, "estornar o segundo")
		third := pay(failed.ID, 450, "terceira tentativa")
		expect(t, third, 201, "pagar pela terceira vez")
		var adj3 finance.PayAdjustment
		third.json(t, &adj3)
		expect(t, pay(failed.ID, 450, "de novo"), 409, "e de novo, sem estorno")
		if a := row(report(owner, panel), f.courierA.ID); a.AdjustmentsCents != 450 || a.TotalCents != 1750 {
			t.Fatalf("depois da terceira: %+v", a)
		}
		// O banco segura mesmo sem o código: segundo pagamento preso ao mesmo estorno, e
		// estorno de pagamento de outra viagem.
		other := failedWith(t, f, f.courierA.ID, f.courierUA)
		for _, q := range []string{
			`INSERT INTO app.courier_pay_adjustments (delivery_id, courier_id, kind, amount_cents, after_reversal_id, reason, recorded_by)
			 SELECT delivery_id, courier_id, 'trip_pay', 1, after_reversal_id, 'x', recorded_by FROM app.courier_pay_adjustments WHERE id = '` + adj2.ID + `'`,
			`INSERT INTO app.courier_pay_adjustments (delivery_id, courier_id, kind, amount_cents, reason, recorded_by)
			 SELECT delivery_id, courier_id, 'trip_pay', 1, 'x', recorded_by FROM app.courier_pay_adjustments WHERE id = '` + adj2.ID + `'`,
			`INSERT INTO app.courier_pay_adjustments (delivery_id, courier_id, kind, amount_cents, reverses_id, reason, recorded_by)
			 SELECT '` + other.ID + `', courier_id, 'reversal', -1, id, 'x', recorded_by FROM app.courier_pay_adjustments WHERE id = '` + adj3.ID + `'`,
		} {
			err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, q); return err })
			if err == nil || !strings.Contains(err.Error(), "courier_pay_adjustments_") {
				t.Fatalf("o banco aceitou ou recusou por outro motivo (%v): %s", err, q)
			}
		}
	})

	t.Run("dia pelo fuso da loja", func(t *testing.T) {
		d := deliveredWith(t, f, f.courierB.ID, f.courierUB, nil)
		// 02:30 UTC do dia 10 = 23:30 do dia 9 em São Paulo.
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE app.deliveries SET finished_at = '2026-03-10T02:30:00Z' WHERE id = $1`, d.ID)
			return err
		})
		if b := row(report(owner, panel+"?from=2026-03-09&to=2026-03-09"), f.courierB.ID); b.Deliveries != 1 {
			t.Fatalf("dia 9 deveria ter a entrega das 23:30: %+v", b)
		}
		if b := row(report(owner, panel+"?from=2026-03-10&to=2026-03-10"), f.courierB.ID); b.Deliveries != 0 {
			t.Fatalf("dia 10 não deveria ter nada: %+v", b)
		}
	})

	t.Run("cada entregador vê só o próprio pagamento", func(t *testing.T) {
		a := report(courierA, "/api/v1/courier/pay")
		if len(a.Couriers) != 1 || a.Couriers[0].CourierID != f.courierA.ID || a.Couriers[0].TotalCents != 1750 {
			t.Fatalf("A vê: %+v", a.Couriers)
		}
		for _, v := range a.FailedTrips {
			if v.CourierID != f.courierA.ID {
				t.Fatalf("A vê viagem de outro: %+v", v)
			}
		}
		if b := report(courierB, "/api/v1/courier/pay"); len(b.Couriers) != 1 || b.Couriers[0].CourierID != f.courierB.ID || len(b.FailedTrips) != 0 {
			t.Fatalf("B vê: %+v", b)
		}
	})

	t.Run("período, permissões e outro estabelecimento", func(t *testing.T) {
		expect(t, owner.do("GET", panel+"?from=2026-03-10&to=2026-03-09", nil, "", nil), 422, "fim antes do início")
		expect(t, owner.do("GET", panel+"?from=2026-01-01&to=2026-02-15", nil, "", nil), 422, "mais de 31 dias")
		expect(t, owner.do("GET", panel+"?from=2026-03-10", nil, "", nil), 422, "só uma data")
		expect(t, owner.do("GET", panel+"?from=2026-03-01&to=2026-03-31", nil, "", nil), 200, "31 dias")
		disp := newClient(t, srv)
		expect(t, disp.login(addStaff(t, f, "dispatcher"), testPassword), 200, "login despachante")
		expect(t, disp.do("GET", panel, nil, "", nil), 403, "despachante lê")
		expect(t, disp.do("POST", panel+"/rules", map[string]any{"kind": "none"}, ids.New(), nil), 403, "despachante muda regra")
		expect(t, disp.do("GET", "/api/v1/courier/pay", nil, "", nil), 403, "despachante usa a rota do entregador")
		expect(t, courierA.do("GET", panel, nil, "", nil), 403, "entregador vê todos")
		expect(t, courierA.do("POST", panel+"/rules", map[string]any{"kind": "none"}, ids.New(), nil), 403, "entregador muda regra")
		aud := newClient(t, srv)
		expect(t, aud.login(addStaff(t, f, "auditor"), testPassword), 200, "login auditor")
		expect(t, aud.do("GET", panel, nil, "", nil), 200, "auditor lê")
		expect(t, aud.do("POST", panel+"/rules", map[string]any{"kind": "none"}, ids.New(), nil), 403, "auditor muda regra")
		failed := failedWith(t, f, f.courierB.ID, f.courierUB)
		g := newFixture(t, "http-pay-outro")
		alien := newClient(t, srv)
		expect(t, alien.login(g.ownerEmail, testPassword), 200, "login do outro dono")
		expect(t, alien.do("POST", "/api/v1/deliveries/"+failed.ID+"/trip-pay", map[string]any{"amount_cents": 1, "reason": "x"}, ids.New(), nil), 404, "pagar viagem alheia")
		if r := report(alien, panel); len(r.Couriers) != 0 || len(r.FailedTrips) != 0 {
			t.Fatalf("outro estabelecimento viu: %+v", r)
		}
	})

	t.Run("ajuste e regra não se editam", func(t *testing.T) {
		for _, q := range []string{
			`UPDATE app.courier_pay_rules SET per_delivery_cents = 1`,
			`UPDATE app.courier_pay_adjustments SET amount_cents = 1`,
			`DELETE FROM app.courier_pay_adjustments`,
		} {
			if err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, q); return err }); err == nil {
				t.Fatalf("passou: %s", q)
			}
		}
	})
}
