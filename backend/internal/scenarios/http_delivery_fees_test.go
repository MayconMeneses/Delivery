package scenarios

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/deliveryfees"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/ids"
)

// Sugestão da taxa por bairro (D-13): o sistema sugere, quem atende decide, e o pedido guarda os dois.
func TestHTTPDeliveryFees(t *testing.T) {
	f, other := newFixture(t, "taxas"), newFixture(t, "taxas-outra")
	srv := newAPI(t, nil)
	login := func(email string) *client {
		c := newClient(t, srv)
		expect(t, c.login(email, testPassword), 200, "login "+email)
		return c
	}
	owner, stranger := login(f.ownerEmail), login(other.ownerEmail)
	manager, attendant := login(addStaff(t, f, "manager")), login(addStaff(t, f, "attendant"))

	const table = "/api/v1/delivery-fees"
	create := func(c *client, place, city string, cents int64) resp {
		return c.do("POST", table, map[string]any{"place": place, "city": city, "fee_cents": cents}, ids.New(), nil)
	}
	list := func(c *client) deliveryfees.Table {
		t.Helper()
		r := c.do("GET", table, nil, "", nil)
		expect(t, r, 200, "ver a tabela")
		var out deliveryfees.Table
		r.json(t, &out)
		return out
	}
	address := func(district, city string) string {
		t.Helper()
		var id string
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			a, err := customers.AddAddress(ctx, tx, f.ownerID, f.customer.ID, customers.AddressInput{
				Street: "Rua da Taxa", District: district, City: city, State: "CE"})
			id = a.ID
			return err
		})
		return id
	}
	suggestion := func(c *client, addressID string) *deliveryfees.Fee {
		t.Helper()
		r := c.do("GET", "/api/v1/addresses/"+addressID+"/delivery-fee", nil, "", nil)
		expect(t, r, 200, "sugestão")
		var out struct{ Suggestion *deliveryfees.Fee }
		r.json(t, &out)
		return out.Suggestion
	}
	order := func(c *client, addressID string, fee int64) orders.Order {
		t.Helper()
		r := c.do("POST", "/api/v1/orders", map[string]any{
			"customer_id": f.customer.ID, "address_id": addressID, "delivery_fee_cents": fee, "payment_method": "pix",
			"items": []map[string]any{{"description": "Marmita", "quantity": 1, "unit_price_cents": 2000}},
		}, ids.New(), nil)
		expect(t, r, 201, "criar pedido")
		var o orders.Order
		r.json(t, &o)
		return o
	}

	betania, betania2 := address("BETANIA", "croata"), address("Betânia", "Croatá")
	outraCidade, semBairro := address("Betânia", "Guaraciaba do Norte"), address("", "Croatá")

	if tb := list(owner); len(tb.Fees) != 0 || len(tb.Unpriced) != 2 || tb.Unpriced[0].Addresses != 2 {
		t.Fatalf("sem tabela: esperava 2 lugares sem preço, o primeiro com 2 endereços: %+v", tb)
	}
	if o := order(attendant, betania, 900); o.SuggestedFeeCents != nil || o.DeliveryFeeCents != 900 {
		t.Fatalf("lugar sem preço: sugestão deveria ser nula: %+v", o)
	}

	r := create(manager, " Betânia ", "Croatá", 800)
	expect(t, r, 201, "gerente põe preço")
	var fee deliveryfees.Fee
	r.json(t, &fee)
	if fee.Place != "Betânia" || fee.FeeCents != 800 || fee.Version != 1 {
		t.Fatalf("taxa gravada: %+v", fee)
	}
	expect(t, create(owner, "betania", "CROATA", 500), 409, "mesmo lugar escrito de outro jeito")

	for what, id := range map[string]string{"sem acento e maiúsculo": betania, "com acento": betania2} {
		if s := suggestion(attendant, id); s == nil || s.FeeCents != 800 {
			t.Fatalf("%s: esperava 800, veio %+v", what, s)
		}
	}
	for what, id := range map[string]string{"mesmo nome em outra cidade": outraCidade, "endereço sem bairro": semBairro} {
		if s := suggestion(attendant, id); s != nil {
			t.Fatalf("%s: não deveria sugerir, veio %+v", what, s)
		}
	}
	if tb := list(attendant); len(tb.Fees) != 1 || len(tb.Unpriced) != 1 || tb.Unpriced[0].City != "Guaraciaba do Norte" {
		t.Fatalf("tabela com um preço: %+v", tb)
	}

	// Quem atende pode cobrar outro valor (inclusive zero); o pedido guarda o sugerido e o cobrado.
	first := order(attendant, betania, 0)
	if first.DeliveryFeeCents != 0 || first.SuggestedFeeCents == nil || *first.SuggestedFeeCents != 800 || first.TotalCents != 2000 {
		t.Fatalf("pedido com taxa mudada: %+v", first)
	}

	path := table + "/" + fee.ID
	set := func(c *client, cents int64, version int32) resp {
		return c.do("PUT", path, map[string]any{"fee_cents": cents, "expected_version": version}, ids.New(), nil)
	}
	expect(t, set(owner, 1000, 1), 200, "trocar preço")
	expect(t, set(manager, 1200, 1), 409, "trocar com versão antiga")
	r = owner.do("GET", "/api/v1/orders/"+first.ID, nil, "", nil)
	expect(t, r, 200, "pedido antigo")
	var again orders.Order
	r.json(t, &again)
	if again.SuggestedFeeCents == nil || *again.SuggestedFeeCents != 800 || again.TotalCents != 2000 {
		t.Fatalf("mudar a tabela mudou um pedido já feito: %+v", again)
	}

	for what, r := range map[string]resp{
		"negativa": create(owner, "Lugar A", "Croatá", -1), "acima do teto": create(owner, "Lugar B", "Croatá", 100_001),
		"sem lugar": create(owner, " ", "Croatá", 500), "sem cidade": create(owner, "Lugar C", "", 500),
		"só pontuação": create(owner, "---", "Croatá", 500), "troca negativa": set(owner, -1, 2),
	} {
		expect(t, r, 422, what)
	}
	expect(t, create(owner, "Retirada perto", "Croatá", 0), 201, "taxa zero escrita de propósito")

	// Atendente consulta, mas não muda a tabela.
	expect(t, create(attendant, "Centro", "Croatá", 300), 403, "atendente criando")
	expect(t, set(attendant, 1, 2), 403, "atendente trocando")
	remove := func(c *client, version int32) resp {
		return c.do("POST", path+"/remove", map[string]any{"expected_version": version}, ids.New(), nil)
	}
	expect(t, remove(attendant, 2), 403, "atendente removendo")

	// Outra loja não vê nem alcança nada, e a tabela dela é só dela.
	if tb := list(stranger); len(tb.Fees) != 0 || len(tb.Unpriced) != 0 {
		t.Fatalf("outra loja vê a tabela: %+v", tb)
	}
	expect(t, set(stranger, 1, 2), 404, "outra loja trocando")
	expect(t, remove(stranger, 2), 404, "outra loja removendo")
	expect(t, stranger.do("GET", "/api/v1/addresses/"+betania+"/delivery-fee", nil, "", nil), 404, "outra loja pedindo sugestão")
	expect(t, create(stranger, "Betânia", "Croatá", 100), 201, "outra loja com o mesmo lugar")
	if s := suggestion(owner, betania); s == nil || s.FeeCents != 1000 {
		t.Fatalf("preço da outra loja vazou: %+v", s)
	}

	expect(t, remove(manager, 1), 409, "remover com versão antiga")
	expect(t, remove(manager, 2), 200, "remover")
	expect(t, remove(manager, 2), 404, "remover de novo")
	if s := suggestion(attendant, betania); s != nil {
		t.Fatalf("lugar removido ainda sugere: %+v", s)
	}

	// Quem mudou e quando ficam na auditoria.
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		err := tx.QueryRow(ctx, `SELECT count(*) FROM app.audit_log WHERE entity_id = $1
			AND action IN ('delivery_fee.created', 'delivery_fee.changed', 'delivery_fee.removed')`, fee.ID).Scan(&n)
		if err == nil && n != 3 {
			t.Fatalf("auditoria: esperava 3 registros, há %d", n)
		}
		return err
	})
}
