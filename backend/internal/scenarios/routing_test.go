package scenarios

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/couriers"
	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/routing"
)

// readyOrders marca o ponto de saída e deixa n pedidos prontos, em pontos diferentes.
func readyOrders(t *testing.T, f fixture, n int) []orders.Order {
	t.Helper()
	var out []orders.Order
	err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		lat, lng := -23.5450, -46.6300
		if _, err := routing.SetOrigin(ctx, tx, f.ownerID, routing.OriginInput{Lat: &lat, Lng: &lng}); err != nil {
			return err
		}
		out = append(out, f.order)
		for i := 1; i < n; i++ {
			la, lo := lat-0.002*float64(i), lng+0.003*float64(i)
			a, err := customers.AddAddress(ctx, tx, f.ownerID, f.customer.ID, customers.AddressInput{
				Street: "Rua Fictícia", Number: "200", City: "São Paulo", State: "SP", Lat: &la, Lng: &lo, LocationConfirmed: true})
			if err != nil {
				return err
			}
			o, err := newOrder(ctx, tx, f, a.ID)
			if err != nil {
				return err
			}
			out = append(out, o)
		}
		for i := range out {
			o, err := orders.Advance(ctx, tx, f.ownerID, out[i].ID, "ready", out[i].Version)
			if err != nil {
				return err
			}
			o.DeliveryID = out[i].DeliveryID
			out[i] = o
		}
		return nil
	})
	if err != nil {
		t.Fatalf("preparar pedidos: %v", err)
	}
	return out
}

func newOrder(ctx context.Context, tx pgx.Tx, f fixture, addressID string) (orders.Order, error) {
	return orders.Create(ctx, tx, f.ownerID, orders.CreateInput{CustomerID: f.customer.ID, AddressID: addressID, PaymentMethod: "pix",
		Items: []orders.Item{{Description: "Marmita", Quantity: 1, UnitPriceCents: 1000}}})
}

// storePlan calcula e grava; spoil (opcional) adultera a solução antes de gravar.
func storePlan(t *testing.T, f fixture, spoil func(*routing.Solution)) routing.Plan {
	t.Helper()
	var plan routing.Plan
	err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		p, err := routing.Snapshot(ctx, tx, routing.PlanInput{})
		if err != nil {
			return err
		}
		s, err := routing.NewPlanner().Run(ctx, f.tenantID, p)
		if err != nil {
			return err
		}
		if spoil != nil {
			spoil(&s)
		}
		plan, err = routing.Store(ctx, tx, f.ownerID, routing.DefaultReason, *p, s)
		return err
	})
	if err != nil {
		t.Fatalf("planejar: %v", err)
	}
	return plan
}

func applyPlan(t *testing.T, f fixture, id string) error {
	t.Helper()
	return in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		_, err := routing.Apply(ctx, tx, f.ownerID, id)
		return err
	})
}

func countRoutes(t *testing.T, f fixture, status string) (n int) {
	t.Helper()
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM app.routes WHERE status = $1`, status).Scan(&n)
	})
	return n
}

func must(t *testing.T, f fixture, fn func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()
	if err := in(t, f.dispatcher, fn); err != nil {
		t.Fatal(err)
	}
}

func deliveriesOf(t *testing.T, f fixture, list []orders.Order) map[string]deliveries.Delivery {
	t.Helper()
	out := map[string]deliveries.Delivery{}
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		for _, o := range list {
			d, err := deliveries.Get(ctx, tx, o.DeliveryID)
			if err != nil {
				return err
			}
			out[d.ID] = d
		}
		return nil
	})
	return out
}

func TestRoutePlanApply(t *testing.T) {
	f := newFixture(t, "rota")
	list := readyOrders(t, f, 4)
	plan := storePlan(t, f, nil)
	if plan.Status != "proposed" || plan.SolverStatus != routing.SolverFeasible || plan.EstimateMethod != routing.MethodStraightLine {
		t.Fatalf("proposta inesperada: %+v", plan)
	}
	for _, d := range deliveriesOf(t, f, list) {
		if d.Status != "pending" {
			t.Fatalf("planejar mexeu na entrega: %+v", d)
		}
	}
	if err := applyPlan(t, f, plan.ID); err != nil {
		t.Fatalf("aplicar: %v", err)
	}
	user := map[string]string{f.courierA.ID: f.courierUA, f.courierB.ID: f.courierUB}
	got := deliveriesOf(t, f, list)
	owner := map[string]string{}
	for _, r := range plan.Routes {
		var pos map[string]int
		must(t, f, func(ctx context.Context, tx pgx.Tx) (err error) {
			pos, err = routing.StopPositions(ctx, tx, user[r.CourierID])
			return err
		})
		for i, st := range r.Stops {
			owner[st.DeliveryID] = r.CourierID
			if d := got[st.DeliveryID]; d.Status != "assigned" || d.CourierID != r.CourierID || pos[d.ID] != i+1 {
				t.Errorf("parada %d errada: %+v posição %d", i+1, d, pos[d.ID])
			}
		}
	}
	if len(owner) != len(list) {
		t.Fatalf("%d entregas na rota, esperava %d", len(owner), len(list))
	}
	if err := applyPlan(t, f, plan.ID); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("aplicar duas vezes: %v", err)
	}
	if n := countRoutes(t, f, "active"); n != len(plan.Routes) {
		t.Fatalf("%d rotas ativas", n)
	}

	t.Run("replanejar cria revisão nova e mantém os entregadores", func(t *testing.T) {
		again := storePlan(t, f, nil)
		if err := applyPlan(t, f, again.ID); err != nil {
			t.Fatal(err)
		}
		if a, s := countRoutes(t, f, "active"), countRoutes(t, f, "superseded"); a != len(plan.Routes) || s != len(plan.Routes) {
			t.Errorf("ativas %d, antigas %d", a, s)
		}
		for _, r := range again.Routes {
			for _, st := range r.Stops {
				if owner[st.DeliveryID] != r.CourierID {
					t.Error("replanejar trocou o entregador de uma entrega atribuída")
				}
			}
		}
	})

	t.Run("quem já coletou entra só com o que leva", func(t *testing.T) {
		r := plan.Routes[0]
		picked := r.Stops[0].DeliveryID
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			_, err := deliveries.PickUp(ctx, tx, user[r.CourierID], picked, got[picked].Version)
			return err
		})
		p := storePlan(t, f, nil)
		for _, x := range p.Routes {
			if x.CourierID != r.CourierID {
				continue
			}
			if len(x.Stops) != 1 || x.Stops[0].DeliveryID != picked || x.Start != routing.StartOrigin {
				t.Errorf("rota de quem está na rua: %+v", x)
			}
		}
		for _, u := range p.Unallocated {
			if u.DeliveryID == picked || u.Reason != routing.ReasonCourierOnRoute || owner[u.DeliveryID] != r.CourierID {
				t.Errorf("fora da rota inesperado: %+v", u)
			}
		}
	})
}

// Cenários críticos 3 e 4, e os demais fatos novos: a proposta velha é recusada por inteiro.
func TestRoutePlanRejectedWhenOperationChanged(t *testing.T) {
	type change func(ctx context.Context, tx pgx.Tx, f fixture, list []orders.Order, plan routing.Plan) error
	cases := map[string]change{
		"pedido cancelado": func(ctx context.Context, tx pgx.Tx, f fixture, list []orders.Order, _ routing.Plan) error {
			_, err := orders.Cancel(ctx, tx, f.ownerID, list[0].ID, "desistiu", list[0].Version)
			return err
		},
		"entrega coletada": func(ctx context.Context, tx pgx.Tx, f fixture, list []orders.Order, _ routing.Plan) error {
			d, err := deliveries.Assign(ctx, tx, f.ownerID, list[0].DeliveryID, f.courierA.ID, 1)
			if err != nil {
				return err
			}
			_, err = deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version)
			return err
		},
		"atribuída à mão": func(ctx context.Context, tx pgx.Tx, f fixture, list []orders.Order, _ routing.Plan) error {
			_, err := deliveries.Assign(ctx, tx, f.ownerID, list[2].DeliveryID, f.courierB.ID, 1)
			return err
		},
		"entregador saiu": func(ctx context.Context, tx pgx.Tx, f fixture, _ []orders.Order, plan routing.Plan) error {
			_, err := couriers.SetStatus(ctx, tx, f.ownerID, plan.Routes[0].CourierID, "offline")
			return err
		},
		"ponto de saída mudou": func(ctx context.Context, tx pgx.Tx, f fixture, _ []orders.Order, _ routing.Plan) error {
			lat, lng := -23.6, -46.6
			_, err := routing.SetOrigin(ctx, tx, f.ownerID, routing.OriginInput{Lat: &lat, Lng: &lng, ExpectedVersion: 1})
			return err
		},
		"entregador recebeu outra": func(ctx context.Context, tx pgx.Tx, f fixture, _ []orders.Order, plan routing.Plan) error {
			o, err := newOrder(ctx, tx, f, f.address.ID)
			if err != nil {
				return err
			}
			_, err = deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, plan.Routes[0].CourierID, 1)
			return err
		},
	}
	for name, fn := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, "velha")
			list := readyOrders(t, f, 3)
			plan := storePlan(t, f, nil)
			must(t, f, func(ctx context.Context, tx pgx.Tx) error { return fn(ctx, tx, f, list, plan) })
			before := deliveriesOf(t, f, list)
			if err := applyPlan(t, f, plan.ID); !errors.Is(err, apperr.ErrConflict) {
				t.Fatalf("esperava conflito, veio %v", err)
			}
			for id, d := range deliveriesOf(t, f, list) {
				if d != before[id] {
					t.Errorf("a recusa alterou a entrega: %+v -> %+v", before[id], d)
				}
			}
			if countRoutes(t, f, "active") != 0 {
				t.Error("a recusa deixou rota gravada")
			}
		})
	}
}

// Uma proposta gravada que tenta tirar entrega de quem já a tem é barrada na aplicação.
func TestRoutePlanCannotTransferAssigned(t *testing.T) {
	f := newFixture(t, "custodia")
	list := readyOrders(t, f, 1)
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := deliveries.Assign(ctx, tx, f.ownerID, list[0].DeliveryID, f.courierA.ID, 1)
		return err
	})
	plan := storePlan(t, f, func(s *routing.Solution) { s.Routes[0].CourierID = f.courierB.ID })
	if err := applyPlan(t, f, plan.ID); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("esperava recusa, veio %v", err)
	}
}

// Concorrência: aplicar disputa com outros comandos. Nunca metade, nunca erro inesperado.
func TestConcurrentRouteApply(t *testing.T) {
	for range 5 {
		f := newFixture(t, "corrida")
		list := readyOrders(t, f, 3)
		plan, rival := storePlan(t, f, nil), storePlan(t, f, nil)
		cmds := []func(ctx context.Context, tx pgx.Tx) error{
			func(ctx context.Context, tx pgx.Tx) error {
				_, err := routing.Apply(ctx, tx, f.ownerID, plan.ID)
				return err
			},
			func(ctx context.Context, tx pgx.Tx) error {
				_, err := routing.Apply(ctx, tx, f.ownerID, rival.ID)
				return err
			},
			func(ctx context.Context, tx pgx.Tx) error {
				_, err := deliveries.Assign(ctx, tx, f.ownerID, list[1].DeliveryID, f.courierB.ID, 1)
				return err
			},
			func(ctx context.Context, tx pgx.Tx) error {
				_, err := orders.Cancel(ctx, tx, f.ownerID, list[2].ID, "desistiu", list[2].Version)
				return err
			},
		}
		errs := make([]error, len(cmds))
		var wg sync.WaitGroup
		for i, c := range cmds {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = in(t, f.dispatcher, c)
			}()
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil && !errors.Is(err, apperr.ErrConflict) {
				t.Fatalf("comando %d: %v", i, err)
			}
		}
		applied := errs[0] == nil || errs[1] == nil
		if errs[0] == nil && errs[1] == nil {
			t.Fatal("as duas propostas foram aplicadas")
		}
		if n := countRoutes(t, f, "active"); (n > 0) != applied {
			t.Fatalf("aplicada=%v com %d rotas", applied, n)
		}
		if applied && errs[2] == nil {
			t.Fatal("a proposta e a atribuição manual venceram juntas")
		}
	}
}

func TestRouteSnapshotExclusionsAndIsolation(t *testing.T) {
	f, other := newFixture(t, "excl"), newFixture(t, "outro")

	t.Run("sem ponto de saída não planeja", func(t *testing.T) {
		err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			_, err := routing.Snapshot(ctx, tx, routing.PlanInput{})
			return err
		})
		if !errors.Is(err, apperr.ErrConflict) {
			t.Fatalf("veio %v", err)
		}
	})

	list := readyOrders(t, f, 2)
	var noLoc, notReady, offline orders.Order
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		a, err := customers.AddAddress(ctx, tx, f.ownerID, f.customer.ID, customers.AddressInput{Street: "Sem ponto", City: "São Paulo", State: "SP"})
		if err != nil {
			return err
		}
		for dst, addr := range map[*orders.Order]string{&noLoc: a.ID, &notReady: f.address.ID, &offline: f.address.ID} {
			if *dst, err = newOrder(ctx, tx, f, addr); err != nil {
				return err
			}
		}
		for _, o := range []orders.Order{noLoc, offline} {
			if _, err = orders.Advance(ctx, tx, f.ownerID, o.ID, "ready", o.Version); err != nil {
				return err
			}
		}
		if _, err = deliveries.Assign(ctx, tx, f.ownerID, offline.DeliveryID, f.courierB.ID, 1); err != nil {
			return err
		}
		_, err = couriers.SetStatus(ctx, tx, f.ownerID, f.courierB.ID, "offline")
		return err
	})
	plan := storePlan(t, f, nil)
	got := map[string]string{}
	for _, u := range plan.Unallocated {
		got[u.DeliveryID] = u.Reason
	}
	want := map[string]string{noLoc.DeliveryID: routing.ReasonNoLocation, notReady.DeliveryID: routing.ReasonNotReady,
		offline.DeliveryID: routing.ReasonCourierUnavailable}
	for id, reason := range want {
		if got[id] != reason {
			t.Errorf("%s: %q, esperava %q", id, got[id], reason)
		}
	}
	if len(got) != len(want) || len(plan.Routes) != 1 || len(plan.Routes[0].Stops) != len(list) {
		t.Fatalf("proposta: %+v", plan)
	}

	t.Run("outro estabelecimento não vê nem aplica", func(t *testing.T) {
		if err := applyPlan(t, other, plan.ID); !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("aplicar: %v", err)
		}
		must(t, other, func(ctx context.Context, tx pgx.Tx) error {
			if o, err := routing.GetOrigin(ctx, tx); o != nil || err != nil {
				t.Errorf("ponto de saída vazou: %+v %v", o, err)
			}
			if _, err := routing.GetPlan(ctx, tx, plan.ID); !errors.Is(err, apperr.ErrNotFound) {
				t.Errorf("ler: %v", err)
			}
			return nil
		})
	})
}
