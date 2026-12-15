package scenarios

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/couriers"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/ids"
	"github.com/delivery/backend/internal/routing"
)

func TestHTTPRoutePlans(t *testing.T) {
	f := newFixture(t, "http-rota")
	// Só um entregador disponível, para saber quem recebe a rota.
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := couriers.SetStatus(ctx, tx, f.ownerID, f.courierB.ID, "offline")
		return err
	})
	srv := newAPI(t, nil)
	c, courier := newClient(t, srv), newClient(t, srv)
	expect(t, c.login(f.ownerEmail, testPassword), 200, "login")
	expect(t, courier.login(f.courierEmailA, testPassword), 200, "login entregador")
	const origin, plans = "/api/v1/establishment/location", "/api/v1/route-plans"

	expect(t, c.do("GET", origin, nil, "", nil), 200, "sem ponto de saída")
	expect(t, c.do("POST", plans, map[string]any{}, ids.New(), nil), 409, "planejar sem ponto de saída")
	loc := map[string]any{"lat": -23.545, "lng": -46.63, "expected_version": 0}
	expect(t, c.do("PUT", origin, loc, "", nil), 200, "gravar ponto")
	expect(t, c.do("PUT", origin, loc, "", nil), 409, "gravar com versão velha")
	expect(t, c.do("PUT", origin, map[string]any{"lat": 91, "lng": 0, "expected_version": 1}, "", nil), 422, "coordenada inválida")
	expect(t, c.do("GET", origin, nil, "", nil), 200, "ponto gravado")

	var plan routing.Plan
	r := c.do("POST", plans, map[string]any{}, ids.New(), nil)
	expect(t, r, 201, "nada pronto")
	r.json(t, &plan)
	if plan.Status != "failed" || plan.SolverStatus != routing.SolverNothing || plan.Unallocated[0].Reason != routing.ReasonNotReady {
		t.Fatalf("%+v", plan)
	}
	expect(t, c.do("POST", plans+"/"+plan.ID+"/apply", nil, ids.New(), nil), 409, "aplicar proposta vazia")

	ready := map[string]any{"to": "ready", "expected_version": f.order.Version}
	expect(t, c.do("POST", "/api/v1/orders/"+f.order.ID+"/advance", ready, ids.New(), nil), 200, "pronto")
	expect(t, c.do("POST", plans, map[string]any{"max_stops_per_courier": 99}, ids.New(), nil), 422, "limite absurdo")
	expect(t, c.do("POST", plans, map[string]any{}, "", nil), 400, "sem chave")
	expect(t, c.do("POST", plans, map[string]any{"reason": strings.Repeat("a", 201)}, ids.New(), nil), 422, "motivo longo demais")
	key := ids.New()
	r = c.do("POST", plans, map[string]any{}, key, nil)
	expect(t, r, 201, "planejar")
	r.json(t, &plan)
	if plan.Reason != routing.DefaultReason || len(plan.Changes) != 1 || plan.Changes[0].HadRoute ||
		len(plan.Changes[0].Added) != 1 || plan.Changes[0].CurrentCost != nil {
		t.Fatalf("primeira rota: motivo e diferenças: %s", r.body)
	}
	again := c.do("POST", plans, map[string]any{}, key, nil)
	if string(again.body) != string(r.body) || again.h.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("reenvio diferente: %s", again.body)
	}
	expect(t, c.do("GET", plans+"/"+plan.ID, nil, "", nil), 200, "consultar")

	expect(t, courier.do("GET", plans+"/"+plan.ID, nil, "", nil), 403, "entregador não consulta")
	expect(t, courier.do("POST", plans, map[string]any{}, ids.New(), nil), 403, "entregador não planeja")
	expect(t, courier.do("POST", plans+"/"+plan.ID+"/apply", nil, ids.New(), nil), 403, "entregador não aplica")
	expect(t, courier.do("PUT", origin, loc, "", nil), 403, "entregador não muda o ponto")

	key = ids.New()
	expect(t, c.do("POST", plans+"/"+plan.ID+"/apply", nil, key, nil), 200, "aplicar")
	expect(t, c.do("POST", plans+"/"+plan.ID+"/apply", nil, key, nil), 200, "reenvio da aplicação")
	if countRoutes(t, f, "active") != 1 {
		t.Fatal("o reenvio duplicou a rota")
	}
	r = courier.do("GET", "/api/v1/courier/tasks", nil, "", nil)
	expect(t, r, 200, "tarefas")
	var tasks []struct {
		StopPosition *int `json:"stop_position"`
	}
	r.json(t, &tasks)
	if len(tasks) != 1 || tasks[0].StopPosition == nil || *tasks[0].StopPosition != 1 {
		t.Fatalf("a sequência não chegou ao entregador: %s", r.body)
	}

	// Rota nova: o entregador vê o aviso e o painel vê que falta confirmar.
	first := pendingNotice(t, courier, 1)
	if acks := activeRoutes(t, c); len(acks) != 1 || acks[0].AcknowledgedAt != nil {
		t.Fatalf("painel: %+v", acks)
	}
	ack := "/api/v1/courier/routes/" + first + "/acknowledge"
	expect(t, c.do("POST", ack, nil, ids.New(), nil), 404, "rota de outro (o dono não é o entregador)")
	expect(t, courier.do("POST", "/api/v1/courier/routes/"+ids.New()+"/acknowledge", nil, ids.New(), nil), 404, "rota inexistente")
	expect(t, courier.do("POST", ack, nil, ids.New(), nil), 200, "confirmar")
	expect(t, courier.do("POST", ack, nil, ids.New(), nil), 200, "confirmar de novo")
	pendingNotice(t, courier, 0)
	acks := activeRoutes(t, c)
	if len(acks) != 1 || acks[0].AcknowledgedAt == nil {
		t.Fatalf("painel depois da confirmação: %+v", acks)
	}
	confirmedAt := *acks[0].AcknowledgedAt
	expect(t, courier.do("POST", ack, nil, ids.New(), nil), 200, "confirmar outra vez")
	if again := activeRoutes(t, c); !again[0].AcknowledgedAt.Equal(confirmedAt) {
		t.Fatal("repetir a confirmação mudou a hora gravada")
	}

	// Na rua com duas entregas, uma já a caminho: a proposta mostra de onde parte e o que fica congelado.
	var second string
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		o, err := newOrder(ctx, tx, f, f.address.ID)
		if err != nil {
			return err
		}
		if _, err = orders.Advance(ctx, tx, f.ownerID, o.ID, "ready", o.Version); err != nil {
			return err
		}
		d, err := deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, f.courierA.ID, 1)
		if err != nil {
			return err
		}
		if d, err = deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
			return err
		}
		second = d.ID
		first, err := deliveries.Get(ctx, tx, f.order.DeliveryID)
		if err != nil {
			return err
		}
		if first, err = deliveries.PickUp(ctx, tx, f.courierUA, first.ID, first.Version); err != nil {
			return err
		}
		_, err = deliveries.Depart(ctx, tx, f.courierUA, first.ID, first.Version)
		return err
	})
	r = c.do("POST", plans, map[string]any{"reason": "  pedido novo  "}, ids.New(), nil)
	expect(t, r, 201, "replanejar com entregador na rua")
	r.json(t, &plan)
	if ch := plan.Changes; plan.Reason != "pedido novo" || len(ch) != 1 || !ch[0].HadRoute ||
		len(ch[0].Added) != 1 || ch[0].Added[0] != second || len(ch[0].Removed) != 0 || ch[0].CurrentCost != nil {
		t.Fatalf("replanejamento: motivo e diferenças: %s", r.body)
	}
	if len(plan.Routes) != 1 {
		t.Fatalf("%s", r.body)
	}
	if x := plan.Routes[0]; x.Start != routing.StartInExecution || len(x.Frozen) != 1 || x.Frozen[0] != f.order.DeliveryID ||
		len(x.Stops) != 1 || x.Stops[0].DeliveryID != second {
		t.Fatalf("rota de quem está na rua: %s", r.body)
	}
	expect(t, c.do("POST", plans+"/"+plan.ID+"/apply", nil, ids.New(), nil), 200, "aplicar com entregador na rua")

	// A ordem mudou (entrou uma entrega): aviso de novo; a revisão antiga não se confirma mais.
	second2 := pendingNotice(t, courier, 2)
	expect(t, courier.do("POST", ack, nil, ids.New(), nil), 409, "confirmar revisão substituída")
	expect(t, courier.do("POST", "/api/v1/courier/routes/"+second2+"/acknowledge", nil, ids.New(), nil), 200, "confirmar a nova")

	// Recalcular sem mudar nada para ele: nova revisão, sem aviso.
	r = c.do("POST", plans, map[string]any{}, ids.New(), nil)
	expect(t, r, 201, "recalcular igual")
	r.json(t, &plan)
	if ch := plan.Changes; len(ch) != 1 || len(ch[0].Added)+len(ch[0].Removed) != 0 || ch[0].Reordered ||
		ch[0].CurrentCost == nil || *ch[0].CurrentCost != ch[0].ProposedCost {
		t.Fatalf("recálculo sem mudança: %s", r.body)
	}
	expect(t, c.do("POST", plans+"/"+plan.ID+"/apply", nil, ids.New(), nil), 200, "aplicar igual")
	pendingNotice(t, courier, 0)
	if acks := activeRoutes(t, c); len(acks) != 1 || acks[0].Revision != 3 || acks[0].AcknowledgedAt == nil {
		t.Fatalf("rota sem mudança pediu confirmação: %+v", acks)
	}

	// Rota cumprida: some do painel e não gera aviso, mesmo sem confirmação.
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE app.routes SET acknowledged_at = NULL WHERE status = 'active'`)
		return err
	})
	pendingNotice(t, courier, 3)
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		for _, id := range []string{second, f.order.DeliveryID} {
			d, err := deliveries.Get(ctx, tx, id)
			if err != nil {
				return err
			}
			if d.Status == deliveries.StatusPickedUp {
				if d, err = deliveries.Depart(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
					return err
				}
			}
			if _, err = deliveries.Complete(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
				return err
			}
		}
		return nil
	})
	pendingNotice(t, courier, 0)
	if acks := activeRoutes(t, c); len(acks) != 0 {
		t.Fatalf("rota cumprida continua no painel: %+v", acks)
	}
}

// pendingNotice confere o aviso do entregador: revision 0 = nada pendente. Devolve o id da rota.
func pendingNotice(t *testing.T, courier *client, revision int32) string {
	t.Helper()
	r := courier.do("GET", "/api/v1/courier/route-notice", nil, "", nil)
	expect(t, r, 200, "aviso de rota")
	var n struct{ Pending *routing.Notice }
	r.json(t, &n)
	switch {
	case revision == 0 && n.Pending != nil:
		t.Fatalf("aviso inesperado: %s", r.body)
	case revision == 0:
		return ""
	case n.Pending == nil || n.Pending.Revision != revision:
		t.Fatalf("esperava aviso da revisão %d: %s", revision, r.body)
	}
	return n.Pending.RouteID
}

func activeRoutes(t *testing.T, c *client) []routing.ActiveRoute {
	t.Helper()
	r := c.do("GET", "/api/v1/routes/active", nil, "", nil)
	expect(t, r, 200, "rotas vigentes")
	var out []routing.ActiveRoute
	r.json(t, &out)
	return out
}
