package scenarios

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/finance"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/ids"
)

// deliveredWith conclui um pedido com o entregador indicado, registrando o recebimento.
func deliveredWith(t *testing.T, f fixture, courierID, courierUser string, p *finance.Payment) deliveries.Delivery {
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
		for _, step := range []func(context.Context, pgx.Tx, string, string, int32) (deliveries.Delivery, error){
			deliveries.PickUp, deliveries.Depart, deliveries.Complete,
		} {
			if d, err = step(ctx, tx, courierUser, d.ID, d.Version); err != nil {
				return err
			}
		}
		if p != nil {
			_, err = finance.RecordOnDelivery(ctx, tx, courierUser, d.OrderID, d.ID, courierID, *p, nil)
		}
		return err
	})
	return d
}

// Caixa do entregador (M4, financeiro, parte 3b).
func TestHTTPCashHandover(t *testing.T) {
	f := newFixture(t, "http-cash")
	srv := newAPI(t, nil)
	owner, courier := newClient(t, srv), newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login do dono")
	expect(t, courier.login(f.courierEmailA, testPassword), 200, "login do entregador")

	cash := func(c *client, path string) finance.CourierCash {
		t.Helper()
		var cc finance.CourierCash
		r := c.do("GET", path, nil, "", nil)
		expect(t, r, 200, "caixa "+path)
		if strings.HasPrefix(path, "/api/v1/couriers/") {
			var full struct {
				Cash finance.CourierCash `json:"cash"`
			}
			r.json(t, &full)
			return full.Cash
		}
		r.json(t, &cc)
		return cc
	}
	mine := func() int64 { return cash(courier, "/api/v1/courier/cash").InHandCents }
	handover := func(c *client, courierID string, amount int64, note string) resp {
		return c.do("POST", "/api/v1/couriers/"+courierID+"/cash-handovers",
			map[string]any{"amount_cents": amount, "note": note}, ids.New(), nil)
	}

	// A recebe R$ 10 + R$ 20 em dinheiro e R$ 5 em Pix; B recebe R$ 7 em dinheiro.
	deliveredWith(t, f, f.courierA.ID, f.courierUA, &finance.Payment{Method: "cash", AmountCents: 1000})
	d2 := deliveredWith(t, f, f.courierA.ID, f.courierUA, &finance.Payment{Method: "cash", AmountCents: 2000})
	deliveredWith(t, f, f.courierA.ID, f.courierUA, &finance.Payment{Method: "pix", AmountCents: 500})
	deliveredWith(t, f, f.courierB.ID, f.courierUB, &finance.Payment{Method: "cash", AmountCents: 700})

	t.Run("cada entregador vê só o próprio dinheiro; Pix não conta", func(t *testing.T) {
		if got := mine(); got != 3000 {
			t.Fatalf("A deveria ter R$ 30,00, tem %d", got)
		}
		var all []finance.CourierCash
		r := owner.do("GET", "/api/v1/finance/cash", nil, "", nil)
		expect(t, r, 200, "caixa de todos")
		r.json(t, &all)
		got := map[string]int64{}
		for _, c := range all {
			got[c.CourierID] = c.InHandCents
		}
		if got[f.courierA.ID] != 3000 || got[f.courierB.ID] != 700 || all[0].CourierID != f.courierA.ID {
			t.Fatalf("caixas: %+v", all)
		}
	})

	t.Run("estorno de dinheiro sai do caixa", func(t *testing.T) {
		var l paymentList
		r := owner.do("GET", "/api/v1/orders/"+d2.OrderID+"/payments", nil, "", nil)
		expect(t, r, 200, "lançamentos")
		r.json(t, &l)
		expect(t, owner.do("POST", "/api/v1/payments/"+l.Entries[0].ID+"/reverse",
			map[string]any{"reason": "cliente pagou por Pix"}, ids.New(), nil), 201, "estorno")
		if got := mine(); got != 1000 {
			t.Fatalf("depois do estorno, A deveria ter R$ 10,00, tem %d", got)
		}
	})

	t.Run("entrega de dinheiro: diferença exige observação e continua no saldo", func(t *testing.T) {
		expect(t, handover(owner, f.courierA.ID, 800, ""), 422, "R$ 8 de R$ 10 sem observação")
		r := handover(owner, f.courierA.ID, 800, "faltaram R$ 2, combina amanhã")
		expect(t, r, 201, "R$ 8 com observação")
		var h finance.Handover
		r.json(t, &h)
		if h.ExpectedCents != 1000 || h.AmountCents != 800 {
			t.Fatalf("registro: %+v", h)
		}
		if got := mine(); got != 200 {
			t.Fatalf("A deveria ficar com R$ 2,00, tem %d", got)
		}
		expect(t, handover(owner, f.courierA.ID, 200, ""), 201, "acerto exato sem observação")
		if got := cash(owner, "/api/v1/couriers/"+f.courierA.ID+"/cash"); got.InHandCents != 0 || got.HandedCents != 1000 || got.LastHandoverAt == nil {
			t.Fatalf("caixa zerado esperado: %+v", got)
		}
		if b := cash(owner, "/api/v1/couriers/"+f.courierB.ID+"/cash"); b.InHandCents != 700 {
			t.Fatalf("o caixa de B mudou: %+v", b)
		}
		expect(t, handover(owner, f.courierA.ID, 0, "nada"), 422, "valor zero")
	})

	t.Run("dois gerentes registrando o mesmo dinheiro ao mesmo tempo", func(t *testing.T) {
		deliveredWith(t, f, f.courierA.ID, f.courierUA, &finance.Payment{Method: "cash", AmountCents: 1500})
		other := newClient(t, srv)
		expect(t, other.login(f.ownerEmail, testPassword), 200, "segunda sessão")
		var wg sync.WaitGroup
		codes := make([]int, 2)
		for i, c := range []*client{owner, other} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes[i] = handover(c, f.courierA.ID, 1500, "").status
			}()
		}
		wg.Wait()
		ok := 0
		for _, c := range codes {
			if c == 201 {
				ok++
			} else if c != 422 {
				t.Fatalf("status inesperado: %v", codes)
			}
		}
		if ok != 1 || mine() != 0 {
			t.Fatalf("esperava um registro só: %v, saldo %d", codes, mine())
		}
	})

	t.Run("permissões e outro estabelecimento", func(t *testing.T) {
		disp := newClient(t, srv)
		expect(t, disp.login(addStaff(t, f, "dispatcher"), testPassword), 200, "login despachante")
		expect(t, handover(disp, f.courierA.ID, 100, "x"), 403, "despachante registra")
		expect(t, handover(courier, f.courierA.ID, 100, "x"), 403, "entregador registra")
		expect(t, courier.do("GET", "/api/v1/finance/cash", nil, "", nil), 403, "entregador vê todos")
		expect(t, disp.do("GET", "/api/v1/courier/cash", nil, "", nil), 403, "despachante usa a rota do entregador")
		g := newFixture(t, "http-cash-outro")
		alien := newClient(t, srv)
		expect(t, alien.login(g.ownerEmail, testPassword), 200, "login do outro dono")
		expect(t, handover(alien, f.courierA.ID, 100, "x"), 404, "registrar no entregador alheio")
		expect(t, alien.do("GET", "/api/v1/couriers/"+f.courierA.ID+"/cash", nil, "", nil), 404, "ler caixa alheio")
		if got := mine(); got != 0 {
			t.Fatalf("caixa mudou: %d", got)
		}
	})

	t.Run("registro não se edita", func(t *testing.T) {
		err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE app.cash_handovers SET amount_cents = 1 WHERE courier_id = $1`, f.courierA.ID)
			return err
		})
		if err == nil {
			t.Fatal("UPDATE em cash_handovers passou")
		}
	})
}

// A trava do entregador, sem depender de dois pedidos HTTP colidirem por acaso: a primeira
// transação registra e fica aberta; a segunda tem de esperar e, depois, ver o saldo já zerado.
// Sem a trava, a segunda lê o mesmo saldo e registra o mesmo dinheiro de novo.
func TestCashHandoverLocksCourier(t *testing.T) {
	f := newFixture(t, "cash-lock")
	deliveredWith(t, f, f.courierA.ID, f.courierUA, &finance.Payment{Method: "cash", AmountCents: 1500})
	second := make(chan error, 1)
	err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := finance.RecordHandover(ctx, tx, f.ownerID, f.courierA.ID, 1500, ""); err != nil {
			return err
		}
		go func() {
			second <- in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
				_, err := finance.RecordHandover(ctx, tx, f.ownerID, f.courierA.ID, 1500, "")
				return err
			})
		}()
		select {
		case err := <-second:
			t.Errorf("a segunda transação não esperou a primeira (erro: %v)", err)
			second <- err
		case <-time.After(500 * time.Millisecond):
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-second; err == nil {
		t.Fatal("o mesmo dinheiro foi registrado duas vezes")
	}
	var inHand int64
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		c, err := finance.Cash(ctx, tx, f.courierA.ID)
		inHand = c.InHandCents
		return err
	})
	if inHand != 0 {
		t.Fatalf("saldo depois de uma entrega só: %d", inHand)
	}
}
