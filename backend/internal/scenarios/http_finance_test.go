package scenarios

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/finance"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/ids"
	"github.com/delivery/backend/internal/tenancy"
)

// addStaff cria um usuário do estabelecimento com o perfil pedido e devolve o e-mail.
func addStaff(t *testing.T, f fixture, role string) string {
	t.Helper()
	email := fmt.Sprintf("%s-%s@teste.invalid", role, ids.New()[:8])
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		uid, err := tenancy.CreateUser(ctx, tx, tenancy.NewUser{Email: email, Name: role, Password: testPassword})
		if err != nil {
			return err
		}
		return tenancy.AddMember(ctx, tx, f.ownerID, uid, role)
	})
	return email
}

// onTheWay cria um pedido (R$ 10,00, Pix pendente) já a caminho com o entregador A.
func onTheWay(t *testing.T, f fixture) deliveries.Delivery {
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
		if d, err = deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, f.courierA.ID, 1); err != nil {
			return err
		}
		if d, err = deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
			return err
		}
		d, err = deliveries.Depart(ctx, tx, f.courierUA, d.ID, d.Version)
		return err
	})
	return d
}

type paymentList struct {
	Entries       []finance.Entry `json:"entries"`
	ReceivedCents int64           `json:"received_cents"`
}

// Financeiro do M4 (D-07, partes que não dependem de decisão): recebimento na entrega,
// recebimento pela loja e estorno.
func TestHTTPPayments(t *testing.T) {
	f := newFixture(t, "http-finance")
	srv := newAPI(t, nil)
	owner, courier := newClient(t, srv), newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login do dono")
	expect(t, courier.login(f.courierEmailA, testPassword), 200, "login do entregador")

	complete := func(d deliveries.Delivery, payment any, key string) resp {
		body := map[string]any{"expected_version": d.Version}
		if payment != nil {
			body["payment"] = payment
		}
		return courier.do("POST", "/api/v1/deliveries/"+d.ID+"/complete", body, key, nil)
	}
	entries := func(orderID string) paymentList {
		var l paymentList
		r := owner.do("GET", "/api/v1/orders/"+orderID+"/payments", nil, "", nil)
		expect(t, r, 200, "lançamentos do pedido")
		r.json(t, &l)
		return l
	}
	status := func(id string) string {
		var s string
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT status FROM app.deliveries WHERE id = $1`, id).Scan(&s)
		})
		return s
	}

	t.Run("dinheiro com troco fica no caixa do entregador; reenvio não duplica", func(t *testing.T) {
		d := onTheWay(t, f)
		key := ids.New()
		pay := map[string]any{"method": "cash", "amount_cents": 1000, "tendered_cents": 2000}
		expect(t, complete(d, pay, key), 200, "conclusão com recebimento")
		expect(t, complete(d, pay, key), 200, "reenvio da fila")
		l := entries(d.OrderID)
		if len(l.Entries) != 1 || l.ReceivedCents != 1000 {
			t.Fatalf("esperava 1 lançamento de R$ 10,00: %+v", l)
		}
		e := l.Entries[0]
		if e.CourierID != f.courierA.ID || e.DeliveryID != d.ID || e.Kind != "receipt" || e.TenderedCents == nil || *e.TenderedCents != 2000 {
			t.Fatalf("lançamento errado: %+v", e)
		}
		var audited int
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM app.audit_log WHERE action = 'payment.received'
				AND entity_id = $1 AND after ->> 'courier_id' = $2`, e.ID, f.courierA.ID).Scan(&audited)
		})
		if audited != 1 {
			t.Fatalf("recebimento sem auditoria com o entregador: %d", audited)
		}
	})

	t.Run("aparelho antigo conclui sem recebimento", func(t *testing.T) {
		d := onTheWay(t, f)
		expect(t, complete(d, nil, ids.New()), 200, "conclusão sem recebimento")
		if l := entries(d.OrderID); len(l.Entries) != 0 || l.ReceivedCents != 0 {
			t.Fatalf("lançamento inventado: %+v", l)
		}
	})

	t.Run("valor diferente do total é registrado, não recusado", func(t *testing.T) {
		d := onTheWay(t, f)
		expect(t, complete(d, map[string]any{"method": "pix", "amount_cents": 500}, ids.New()), 200, "recebeu metade")
		if l := entries(d.OrderID); l.ReceivedCents != 500 {
			t.Fatalf("recebido: %+v", l)
		}
	})

	t.Run("dado mal formado recusa a conclusão inteira", func(t *testing.T) {
		d := onTheWay(t, f)
		for _, bad := range []map[string]any{
			{"method": "cash", "amount_cents": 0},
			{"method": "cash", "amount_cents": -100},
			{"method": "cash", "amount_cents": 1000, "tendered_cents": 900},
			{"method": "pix", "amount_cents": 1000, "tendered_cents": 1000},
			{"method": "cheque", "amount_cents": 1000},
			{"method": "cash", "amount_cents": finance.MaxCents + 1},
		} {
			r := complete(d, bad, ids.New())
			if r.status != 422 && r.status != 400 {
				t.Fatalf("%v: esperava 422, veio %d: %s", bad, r.status, r.body)
			}
		}
		if s := status(d.ID); s != deliveries.StatusInTransit {
			t.Fatalf("entrega concluída apesar do recebimento inválido: %s", s)
		}
		if l := entries(d.OrderID); len(l.Entries) != 0 {
			t.Fatalf("lançamento gravado de requisição recusada: %+v", l)
		}
	})

	t.Run("só a conclusão aceita recebimento", func(t *testing.T) {
		var d deliveries.Delivery
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			o, err := newOrder(ctx, tx, f, f.address.ID)
			if err != nil {
				return err
			}
			if _, err = orders.Advance(ctx, tx, f.ownerID, o.ID, "ready", o.Version); err != nil {
				return err
			}
			d, err = deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, f.courierA.ID, 1)
			return err
		})
		r := courier.do("POST", "/api/v1/deliveries/"+d.ID+"/pickup", map[string]any{
			"expected_version": d.Version, "payment": map[string]any{"method": "cash", "amount_cents": 1000}}, ids.New(), nil)
		expect(t, r, 422, "recebimento na coleta")
	})

	t.Run("loja registra Pix antes da entrega e o entregador vê que não precisa cobrar", func(t *testing.T) {
		var d deliveries.Delivery
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			o, err := newOrder(ctx, tx, f, f.address.ID)
			if err != nil {
				return err
			}
			d, err = deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, f.courierA.ID, 1)
			return err
		})
		r := owner.do("POST", "/api/v1/orders/"+d.OrderID+"/payments", map[string]any{"method": "pix", "amount_cents": 1000}, ids.New(), nil)
		expect(t, r, 201, "Pix registrado pela loja")
		var e finance.Entry
		r.json(t, &e)
		if e.CourierID != "" || e.DeliveryID != "" {
			t.Fatalf("Pix da loja foi para o caixa do entregador: %+v", e)
		}
		var tasks []struct {
			Delivery      deliveries.Delivery `json:"delivery"`
			ReceivedCents int64               `json:"received_cents"`
		}
		rt := courier.do("GET", "/api/v1/courier/tasks", nil, "", nil)
		expect(t, rt, 200, "tarefas")
		rt.json(t, &tasks)
		found := false
		for _, x := range tasks {
			if x.Delivery.ID == d.ID {
				found = true
				if x.ReceivedCents != 1000 {
					t.Fatalf("entregador não vê o recebido: %+v", x)
				}
			}
		}
		if !found {
			t.Fatal("entrega não está nas tarefas do entregador")
		}
	})

	t.Run("dinheiro registrado pela loja depois da entrega conta para o entregador", func(t *testing.T) {
		d := onTheWay(t, f)
		expect(t, complete(d, nil, ids.New()), 200, "concluída sem recebimento")
		r := owner.do("POST", "/api/v1/orders/"+d.OrderID+"/payments", map[string]any{"method": "cash", "amount_cents": 1000}, ids.New(), nil)
		expect(t, r, 201, "loja registra o dinheiro")
		var e finance.Entry
		r.json(t, &e)
		if e.CourierID != f.courierA.ID || e.DeliveryID != d.ID {
			t.Fatalf("dinheiro não ficou com o entregador da entrega: %+v", e)
		}
	})

	t.Run("estorno: motivo obrigatório, um por lançamento, estorno não se estorna", func(t *testing.T) {
		d := onTheWay(t, f)
		expect(t, complete(d, map[string]any{"method": "cash", "amount_cents": 1000}, ids.New()), 200, "conclusão")
		orig := entries(d.OrderID).Entries[0]
		path := "/api/v1/payments/" + orig.ID + "/reverse"
		expect(t, owner.do("POST", path, map[string]any{"reason": "  "}, ids.New(), nil), 422, "estorno sem motivo")
		r := owner.do("POST", path, map[string]any{"reason": "valor digitado errado"}, ids.New(), nil)
		expect(t, r, 201, "estorno")
		var rev finance.Entry
		r.json(t, &rev)
		if rev.AmountCents != -1000 || rev.ReversesID != orig.ID || rev.CourierID != f.courierA.ID || rev.Method != "cash" {
			t.Fatalf("estorno errado: %+v", rev)
		}
		expect(t, owner.do("POST", path, map[string]any{"reason": "de novo"}, ids.New(), nil), 409, "segundo estorno")
		expect(t, owner.do("POST", "/api/v1/payments/"+rev.ID+"/reverse", map[string]any{"reason": "x"}, ids.New(), nil), 409, "estorno do estorno")
		l := entries(d.OrderID)
		if l.ReceivedCents != 0 || len(l.Entries) != 2 || l.Entries[0].ReversedBy != rev.ID {
			t.Fatalf("depois do estorno: %+v", l)
		}
		// Banco: nem um segundo estorno direto passa pelo índice único.
		err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO app.payment_entries (order_id, kind, method, amount_cents, reverses_id, reason, recorded_by)
				VALUES ($1, 'reversal', 'cash', -1000, $2, 'direto', $3)`, d.OrderID, orig.ID, f.ownerID)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "23505") {
			t.Fatalf("segundo estorno passou no banco: %v", err)
		}
	})

	t.Run("lançamento não se edita nem se apaga", func(t *testing.T) {
		d := onTheWay(t, f)
		expect(t, complete(d, map[string]any{"method": "card", "amount_cents": 1000}, ids.New()), 200, "conclusão")
		for _, q := range []string{
			`UPDATE app.payment_entries SET amount_cents = 1 WHERE order_id = $1`,
			`DELETE FROM app.payment_entries WHERE order_id = $1`,
		} {
			err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, q, d.OrderID)
				return err
			})
			if err == nil || !strings.Contains(err.Error(), "42501") {
				t.Fatalf("%s: esperava permissão negada, veio %v", q, err)
			}
		}
	})

	t.Run("permissões: só dono e gerente mexem; auditor lê; entregador não lê", func(t *testing.T) {
		d := onTheWay(t, f)
		disp, aud, mgr := newClient(t, srv), newClient(t, srv), newClient(t, srv)
		expect(t, disp.login(addStaff(t, f, "dispatcher"), testPassword), 200, "login despachante")
		expect(t, aud.login(addStaff(t, f, "auditor"), testPassword), 200, "login auditor")
		expect(t, mgr.login(addStaff(t, f, "manager"), testPassword), 200, "login gerente")
		pay := map[string]any{"method": "pix", "amount_cents": 1000}
		path := "/api/v1/orders/" + d.OrderID + "/payments"
		expect(t, disp.do("POST", path, pay, ids.New(), nil), 403, "despachante registra")
		expect(t, aud.do("POST", path, pay, ids.New(), nil), 403, "auditor registra")
		expect(t, courier.do("POST", path, pay, ids.New(), nil), 403, "entregador registra pela loja")
		expect(t, courier.do("GET", path, nil, "", nil), 403, "entregador lê o financeiro")
		expect(t, disp.do("GET", path, nil, "", nil), 403, "despachante lê o financeiro")
		expect(t, aud.do("GET", path, nil, "", nil), 200, "auditor lê")
		expect(t, mgr.do("POST", path, pay, ids.New(), nil), 201, "gerente registra")
	})

	t.Run("outro estabelecimento não enxerga nem lança", func(t *testing.T) {
		d := onTheWay(t, f)
		expect(t, complete(d, map[string]any{"method": "cash", "amount_cents": 1000}, ids.New()), 200, "conclusão")
		entry := entries(d.OrderID).Entries[0]
		g := newFixture(t, "http-finance-outro")
		other := newClient(t, srv)
		expect(t, other.login(g.ownerEmail, testPassword), 200, "login do outro dono")
		expect(t, other.do("GET", "/api/v1/orders/"+d.OrderID+"/payments", nil, "", nil), 404, "ler pedido alheio")
		expect(t, other.do("POST", "/api/v1/orders/"+d.OrderID+"/payments",
			map[string]any{"method": "pix", "amount_cents": 1000}, ids.New(), nil), 404, "lançar em pedido alheio")
		expect(t, other.do("POST", "/api/v1/payments/"+entry.ID+"/reverse", map[string]any{"reason": "x"}, ids.New(), nil), 404, "estornar lançamento alheio")
		if l := entries(d.OrderID); len(l.Entries) != 1 {
			t.Fatalf("o outro estabelecimento mexeu: %+v", l)
		}
	})
}
