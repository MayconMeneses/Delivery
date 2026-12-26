package scenarios

import (
	"context"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/orders"
)

// historyOrder cria um pedido do cliente com a hora de criação escolhida.
func historyOrder(t *testing.T, f fixture, customerID, addressID string, at time.Time) string {
	t.Helper()
	var id string
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		o, err := orders.Create(ctx, tx, f.ownerID, orders.CreateInput{
			CustomerID: customerID, AddressID: addressID, PaymentMethod: "pix", Notes: "sem cebola",
			Items: []orders.Item{{Description: "Pizza", Quantity: 1, UnitPriceCents: 1000}},
		})
		if err != nil {
			return err
		}
		id = o.ID
		_, err = tx.Exec(ctx, `UPDATE app.orders SET created_at = $2 WHERE id = $1`, id, at)
		return err
	})
	return id
}

func historyGet(t *testing.T, c *client, q url.Values) orders.HistoryPage {
	t.Helper()
	r := c.do("GET", "/api/v1/order-history?"+q.Encode(), nil, "", nil)
	expect(t, r, 200, "histórico "+q.Encode())
	var p orders.HistoryPage
	r.json(t, &p)
	return p
}

func historyIDs(p orders.HistoryPage) []string {
	out := []string{}
	for _, o := range p.Orders {
		out = append(out, o.ID)
	}
	return out
}

func TestHTTPOrderHistory(t *testing.T) {
	f, other := newFixture(t, "historico"), newFixture(t, "historico-outra")
	srv := newAPI(t, nil)
	enter := func(email string) *client {
		c := newClient(t, srv)
		expect(t, c.login(email, testPassword), 200, "login "+email)
		return c
	}
	owner, stranger := enter(f.ownerEmail), enter(other.ownerEmail)

	// Sem datas: últimos 7 dias no fuso da loja, com o pedido de agora.
	p := historyGet(t, owner, url.Values{})
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	from, _ := time.Parse("2006-01-02", p.From)
	to, _ := time.Parse("2006-01-02", p.To)
	if to.Sub(from) != 6*24*time.Hour || !slices.Equal(historyIDs(p), []string{f.order.ID}) || p.Total != 1 || p.Next != "" {
		t.Fatalf("padrão: %+v", p)
	}
	if o := p.Orders[0]; o.CustomerName != f.customer.Name || len(o.Items) != 1 || o.FinishedAt != nil || o.DeliveryID != f.order.DeliveryID || o.CreatedAt.IsZero() {
		t.Fatalf("pedido: %+v", o)
	}

	var ana customers.Customer
	var addr customers.Address
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if ana, err = customers.Create(ctx, tx, f.ownerID, customers.CreateInput{Name: "Ana Conceição 100%", Phone: "(88) 98877-6655"}); err != nil {
			return err
		}
		addr, err = customers.AddAddress(ctx, tx, f.ownerID, ana.ID, customers.AddressInput{Street: "Rua B", City: "São Paulo", State: "SP"})
		return err
	})

	// Meia-noite da loja separa os dias.
	last := historyOrder(t, f, ana.ID, addr.ID, time.Date(2026, 3, 10, 23, 59, 59, 999999000, loc))
	first := historyOrder(t, f, ana.ID, addr.ID, time.Date(2026, 3, 11, 0, 0, 0, 0, loc))
	day := func(d string) url.Values { return url.Values{"from": {d}, "to": {d}} }
	if got := historyIDs(historyGet(t, owner, day("2026-03-10"))); !slices.Equal(got, []string{last}) {
		t.Fatalf("dia 10: %v", got)
	}
	if got := historyIDs(historyGet(t, owner, day("2026-03-11"))); !slices.Equal(got, []string{first}) {
		t.Fatalf("dia 11: %v", got)
	}

	// Cancelado aparece com motivo e hora.
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := orders.Cancel(ctx, tx, f.ownerID, last, "cliente desistiu", 1)
		return err
	})
	if o := historyGet(t, owner, day("2026-03-10")).Orders[0]; o.Status != "cancelled" || o.CancelReason != "cliente desistiu" || o.FinishedAt == nil {
		t.Fatalf("cancelado: %+v", o)
	}

	// Busca: sem acento, pedaço, telefone formatado e código. Curinga digitado é letra comum.
	search := func(c *client, term string) []string {
		return historyIDs(historyGet(t, c, url.Values{"from": {"2026-03-01"}, "to": {"2026-03-31"}, "q": {term}}))
	}
	both := []string{first, last}
	for _, term := range []string{"conceicao", "CONCEIÇÃO", "ana c", "100%", "98877-6655", "+55 (88) 98877 6655", "6655"} {
		if got := search(owner, term); !slices.Equal(got, both) {
			t.Errorf("busca %q: %v", term, got)
		}
	}
	for _, term := range []string{"_", "%%", "\\", "ana 2", "1111", "Cliente historico", "#"} {
		if got := search(owner, term); len(got) != 0 {
			t.Errorf("busca %q achou %v", term, got)
		}
	}
	for _, term := range []string{"#" + first[:6], first[:8]} {
		if got := search(owner, term); !slices.Equal(got, []string{first}) {
			t.Errorf("código %q: %v", term, got)
		}
	}
	// Outra loja não acha nem pelo código exato, nem pelo telefone, nem sem busca.
	for _, term := range []string{"#" + first[:8], "98877-6655", "conceicao", ""} {
		if got := search(stranger, term); len(got) != 0 {
			t.Errorf("outra loja, busca %q: %v", term, got)
		}
	}

	expect(t, enter(addStaff(t, f, "attendant")).do("GET", "/api/v1/order-history", nil, "", nil), 200, "atendente")
	expect(t, enter(f.courierEmailA).do("GET", "/api/v1/order-history", nil, "", nil), 403, "entregador")
	for _, bad := range []string{"from=2026-01-01", "from=2026-01-01&to=2027-06-01", "from=x&to=y", "page=abc", "page=%25"} {
		expect(t, owner.do("GET", "/api/v1/order-history?"+bad, nil, "", nil), 422, bad)
	}
}

func TestHTTPOrderHistoryPages(t *testing.T) {
	f := newFixture(t, "historico-paginas")
	owner := newClient(t, newAPI(t, nil))
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login")

	// Todos no mesmo microssegundo: só o identificador separa uma página da outra.
	at := time.Date(2026, 4, 10, 15, 0, 0, 123457000, time.UTC)
	want := map[string]bool{}
	const n = 2*orders.HistoryPageSize + 1
	for range n {
		want[historyOrder(t, f, f.customer.ID, f.address.ID, at)] = true
	}
	q := url.Values{"from": {"2026-04-10"}, "to": {"2026-04-10"}, "q": {"cliente"}}
	seen := map[string]bool{}
	sizes := []int{}
	for {
		p := historyGet(t, owner, q)
		sizes = append(sizes, len(p.Orders))
		for _, o := range p.Orders {
			if seen[o.ID] || !want[o.ID] {
				t.Fatalf("pedido repetido ou de fora: %s", o.ID)
			}
			seen[o.ID] = true
		}
		if p.Next == "" {
			break
		}
		if len(sizes) == 1 {
			if p.Total != n {
				t.Fatalf("total %d", p.Total)
			}
			// Pedido novo entre uma página e outra não empurra nem repete os seguintes.
			historyOrder(t, f, f.customer.ID, f.address.ID, at.Add(time.Hour))
		}
		q.Set("page", p.Next)
	}
	if len(seen) != n || !slices.Equal(sizes, []int{orders.HistoryPageSize, orders.HistoryPageSize, 1}) {
		t.Fatalf("vistos %d, páginas %v", len(seen), sizes)
	}
}
