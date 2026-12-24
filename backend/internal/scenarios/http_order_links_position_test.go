package scenarios

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/orders"
)

// Posição no link do cliente (D-12, parte 2; D-09, decisão 1): só durante aquela entrega, e nunca
// de um jeito que mostre onde mora outro cliente.
func TestOrderLinkPosition(t *testing.T) {
	f := newFixture(t, "link-mapa")
	on, off := newTrackingAPI(t, true), newTrackingAPI(t, false)
	owner, anon, anonOff := newClient(t, on), newClient(t, on), newClient(t, off)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login")

	const awayLat, awayLng = -23.60001, -46.70001 // longe de todos os endereços
	const otherLat, otherLng = -23.57, -46.65     // casa do outro cliente
	place := func(lat, lng float64) {
		t.Helper()
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO app.courier_positions (courier_id, location, accuracy_m)
				VALUES ($1, public.ST_SetSRID(public.ST_MakePoint($3, $2), 4326)::public.geography, 15)`, f.courierA.ID, lat, lng)
			return err
		})
	}
	// position: "ausente", "null" ou o objeto.
	position := func(c *client, code string) string {
		t.Helper()
		r := openLink(c, code)
		expect(t, r, 200, "abrir link")
		var v map[string]json.RawMessage
		r.json(t, &v)
		if p, ok := v["position"]; ok {
			return string(p)
		}
		return "ausente"
	}
	want := func(code, exp, what string) {
		t.Helper()
		got := position(anon, code)
		if exp == "visível" && strings.HasPrefix(got, "{") {
			return
		}
		if got != exp {
			t.Fatalf("%s: esperava posição %s, veio %s", what, exp, got)
		}
	}
	setFinished := func(id string, minutes int) {
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE app.deliveries SET finished_at = now() - $2 * interval '1 minute' WHERE id = $1`, id, minutes)
			return err
		})
	}

	before := makeLink(t, owner, f.order.ID)
	want(before.Code, "ausente", "pedido ainda na loja")

	mine := onTheWay(t, f)
	link := makeLink(t, owner, mine.OrderID).Code
	want(link, "null", "saiu, sem posição ainda")
	place(awayLat, awayLng)
	if got := position(anonOff, link); got != "ausente" {
		t.Fatalf("rastreamento desligado mostrou posição: %s", got)
	}
	var p map[string]any
	if err := json.Unmarshal([]byte(position(anon, link)), &p); err != nil || len(p) != 5 {
		t.Fatalf("posição só pode ter lat, lng, precisão, idade e atual: %v (%v)", p, err)
	}
	if math.Abs(p["lat"].(float64)+23.6) > 1e-9 || math.Abs(p["lng"].(float64)+46.7) > 1e-9 || p["fresh"] != true {
		t.Fatalf("esperava posição atual arredondada para 4 casas: %v", p)
	}
	want(before.Code, "ausente", "outro pedido da loja, sem sair")

	// Posição velha aparece, marcada como não atual; anterior à saída, nunca.
	agePositions(t, f.tenantID, f.courierA.ID, "10 minutes")
	want(link, "null", "posição de antes da saída desta entrega")
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE app.deliveries SET departed_at = now() - interval '1 hour' WHERE id = $1`, mine.ID)
		return err
	})
	if got := position(anon, link); !strings.Contains(got, `"fresh":false`) {
		t.Fatalf("posição de 10 minutos deveria vir como não atual: %s", got)
	}

	// Segunda entrega do mesmo entregador, para outro cliente.
	var other deliveries.Delivery
	var otherOrder orders.Order
	lat, lng := otherLat, otherLng
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		a, err := customers.AddAddress(ctx, tx, f.ownerID, f.customer.ID, customers.AddressInput{
			Street: "Rua do Outro", City: "São Paulo", State: "SP", Lat: &lat, Lng: &lng, LocationConfirmed: true})
		if err != nil {
			return err
		}
		if otherOrder, err = newOrder(ctx, tx, f, a.ID); err != nil {
			return err
		}
		if _, err = orders.Advance(ctx, tx, f.ownerID, otherOrder.ID, "ready", otherOrder.Version); err != nil {
			return err
		}
		if other, err = deliveries.Assign(ctx, tx, f.ownerID, otherOrder.DeliveryID, f.courierA.ID, 1); err != nil {
			return err
		}
		other, err = deliveries.PickUp(ctx, tx, f.courierUA, other.ID, other.Version)
		return err
	})
	place(awayLat, awayLng)
	want(link, "visível", "outra só coletada, entregador longe dela")
	place(otherLat+0.001, otherLng) // ~110 m
	want(link, "null", "perto da casa do outro, ainda não entregue")

	// Sem localização conhecida e ainda não entregue: não dá para medir a distância, então esconde.
	setLocated := func(located bool) {
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE app.orders SET addr_location = CASE WHEN $2
				THEN public.ST_SetSRID(public.ST_MakePoint($4, $3), 4326)::public.geography END WHERE id = $1`,
				otherOrder.ID, located, otherLat, otherLng)
			return err
		})
	}
	place(awayLat, awayLng)
	setLocated(false)
	want(link, "null", "ainda leva pedido sem localização conhecida")
	setLocated(true)
	want(link, "visível", "localização conhecida e longe")

	otherLink := makeLink(t, owner, otherOrder.ID).Code
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		other, err = deliveries.Depart(ctx, tx, f.courierUA, other.ID, other.Version)
		return err
	})
	place(awayLat, awayLng)
	want(link, "null", "duas a caminho ao mesmo tempo (primeiro link)")
	want(otherLink, "null", "duas a caminho ao mesmo tempo (segundo link)")

	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := deliveries.Complete(ctx, tx, f.courierUA, other.ID, other.Version)
		return err
	})
	want(otherLink, "ausente", "entregue: a posição some na hora")
	want(link, "visível", "a outra terminou e o entregador já está longe")
	place(otherLat, otherLng)
	setFinished(other.ID, 30)
	want(link, "null", "ainda na porta do outro cliente, mesmo 30 min depois")

	// Outro endereço sem localização conhecida: espera 5 minutos depois da conclusão.
	setLocated(false)
	place(awayLat, awayLng)
	setFinished(other.ID, 1)
	want(link, "null", "parada sem localização concluída há 1 minuto")
	setFinished(other.ID, 6)
	want(link, "visível", "parada sem localização concluída há 6 minutos")

	// Localização só aproximada não serve de medida: a porta de verdade pode ser onde ele está.
	setLocated(true)
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE app.orders SET addr_quality = 'approximate' WHERE id = $1`, otherOrder.ID)
		return err
	})
	place(otherLat+0.0072, otherLng) // ~800 m do ponto guardado
	setFinished(other.ID, 1)
	want(link, "null", "parada de localização aproximada concluída há 1 minuto")
	setFinished(other.ID, 6)
	want(link, "visível", "parada de localização aproximada concluída há 6 minutos")

	expect(t, owner.do("POST", "/api/v1/orders/"+mine.OrderID+"/links/revoke", nil, "", nil), 200, "cancelar link")
	expect(t, openLink(anon, link), 404, "link cancelado não mostra mais posição")
}
