package scenarios

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/couriers"
	"github.com/delivery/backend/internal/courierview"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/ids"
)

// O que o cliente pediu aparece no painel (com preço) e para o entregador do pedido (sem preço), e só para eles.
func TestHTTPOrderContents(t *testing.T) {
	f, other := newFixture(t, "itens"), newFixture(t, "itens-outra")
	srv := newAPI(t, nil)
	enter := func(email string) *client {
		c := newClient(t, srv)
		expect(t, c.login(email, testPassword), 200, "login "+email)
		return c
	}
	owner, stranger, courier := enter(f.ownerEmail), enter(other.ownerEmail), enter(f.courierEmailA)

	const notes = "sem cebola; troco para R$ 100 <b>campainha quebrada</b>"
	items := []orders.Item{
		{Description: "Pizza grande", Quantity: 2, UnitPriceCents: 4590},
		{Description: "Água", Quantity: 1, UnitPriceCents: 0},
		{Description: "Borda", Quantity: 12, UnitPriceCents: 300},
	}
	r := owner.do("POST", "/api/v1/orders", map[string]any{
		"customer_id": f.customer.ID, "address_id": f.address.ID, "items": items,
		"delivery_fee_cents": 500, "payment_method": "cash", "notes": notes,
	}, ids.New(), nil)
	expect(t, r, 201, "criar pedido")
	var o orders.Order
	r.json(t, &o)

	board := func(c *client) map[string]orders.BoardItem {
		t.Helper()
		r := c.do("GET", "/api/v1/orders", nil, "", nil)
		expect(t, r, 200, "painel")
		var list []orders.BoardItem
		r.json(t, &list)
		out := map[string]orders.BoardItem{}
		for _, b := range list {
			out[b.ID] = b
		}
		return out
	}
	mine := board(owner)
	if b := mine[o.ID]; !reflect.DeepEqual(b.Items, items) || b.Notes != notes {
		t.Fatalf("painel: %+v %q", b.Items, b.Notes)
	}
	// Cada pedido com o próprio conteúdo, sem mistura.
	if b := mine[f.order.ID]; len(b.Items) != 1 || b.Items[0].Description != "Marmita" || b.Notes != "" {
		t.Fatalf("outro pedido da loja: %+v %q", b.Items, b.Notes)
	}
	theirs := board(stranger)
	if _, ok := theirs[o.ID]; ok || len(theirs) != 1 {
		t.Fatalf("outra loja vê o pedido: %+v", theirs)
	}

	tasks := func() resp {
		t.Helper()
		r := courier.do("GET", "/api/v1/courier/tasks", nil, "", nil)
		expect(t, r, 200, "tarefas")
		return r
	}
	if r := tasks(); strings.Contains(string(r.body), "Pizza") {
		t.Fatal("entregador vê pedido que não é dele")
	}
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := couriers.SetStatus(ctx, tx, f.ownerID, f.courierA.ID, "available")
		return err
	})
	expect(t, owner.do("POST", "/api/v1/deliveries/"+o.DeliveryID+"/assign",
		map[string]any{"courier_id": f.courierA.ID, "expected_version": 1}, ids.New(), nil), 200, "atribuir")
	r = tasks()
	var list []courierview.Task
	r.json(t, &list)
	want := []courierview.Item{{Description: "Pizza grande", Quantity: 2}, {Description: "Água", Quantity: 1}, {Description: "Borda", Quantity: 12}}
	if len(list) != 1 || !reflect.DeepEqual(list[0].Items, want) || list[0].Notes != notes {
		t.Fatalf("tarefa: %+v", list)
	}
	if strings.Contains(string(r.body), "unit_price") {
		t.Fatal("o entregador recebeu o preço de cada item")
	}

	// A observação pode ter dado pessoal: não é copiada para a auditoria, que não se apaga.
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		err := tx.QueryRow(ctx, `SELECT count(*) FROM app.audit_log a WHERE a::text LIKE '%campainha quebrada%'`).Scan(&n)
		if err == nil && n != 0 {
			t.Fatalf("observação em %d registros da auditoria", n)
		}
		return err
	})
}
