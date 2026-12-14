package scenarios

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/routing"
)

// Replanejamento com entregador na rua (política provisória, D-06): ele mantém o que leva,
// a entrega a caminho fica congelada à frente e pedido novo não entra na rota dele.
func TestReplanWithCourierOnRoute(t *testing.T) {
	f := newFixture(t, "narua")
	list := readyOrders(t, f, 5)
	ids := make([]string, len(list))
	for i, o := range list {
		ids[i] = o.DeliveryID
	}
	// A leva 0, 1 e 2 (0 já a caminho); 3 é dele, mas ainda não foi coletada; 4 está livre.
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		for i := 0; i < 4; i++ {
			d, err := deliveries.Assign(ctx, tx, f.ownerID, ids[i], f.courierA.ID, 1)
			if err != nil {
				return err
			}
			if i == 3 {
				continue
			}
			if d, err = deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
				return err
			}
			if i == 0 {
				if _, err = deliveries.Depart(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
					return err
				}
			}
		}
		return nil
	})

	plan := storePlan(t, f, nil)
	var a *routing.Route
	for i := range plan.Routes {
		r := &plan.Routes[i]
		if r.CourierID == f.courierA.ID {
			a = r
		}
		for _, st := range r.Stops {
			if st.DeliveryID == ids[4] && r.CourierID == f.courierA.ID {
				t.Error("pedido novo entrou na rota de quem está na rua")
			}
		}
	}
	if a == nil {
		t.Fatalf("sem rota para quem está na rua: %+v", plan)
	}
	var planned []string
	for _, st := range a.Stops {
		planned = append(planned, st.DeliveryID)
	}
	slices.Sort(planned)
	want := []string{ids[1], ids[2]}
	slices.Sort(want)
	if !slices.Equal(planned, want) || a.Start != routing.StartInExecution || !slices.Equal(a.Frozen, []string{ids[0]}) {
		t.Fatalf("rota de quem está na rua: paradas %v, partida %q, congeladas %v", planned, a.Start, a.Frozen)
	}
	if !slices.Contains(plan.Unallocated, routing.Unallocated{DeliveryID: ids[3], Reason: routing.ReasonCourierOnRoute}) {
		t.Errorf("entrega não coletada de quem está na rua: %+v", plan.Unallocated)
	}

	t.Run("recusa se ele concluir uma entrega no meio do cálculo", func(t *testing.T) {
		stale := storePlan(t, f, nil)
		before := deliveriesOf(t, f, list)
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			_, err := deliveries.Complete(ctx, tx, f.courierUA, ids[0], before[ids[0]].Version)
			return err
		})
		if err := applyPlan(t, f, stale.ID); !errors.Is(err, apperr.ErrConflict) {
			t.Fatalf("esperava conflito, veio %v", err)
		}
		if countRoutes(t, f, "active") != 0 {
			t.Error("a recusa deixou rota gravada")
		}
	})

	t.Run("aplica sem mexer em quem leva cada entrega", func(t *testing.T) {
		p := storePlan(t, f, nil)
		var r routing.Route
		for _, x := range p.Routes {
			if x.CourierID == f.courierA.ID {
				r = x
			}
		}
		if r.Start != routing.StartLastDelivered || len(r.Frozen) != 0 {
			t.Fatalf("depois de concluir, devia partir da última entrega: %+v", r)
		}
		before := deliveriesOf(t, f, list)
		if err := applyPlan(t, f, p.ID); err != nil {
			t.Fatalf("aplicar: %v", err)
		}
		after := deliveriesOf(t, f, list)
		for _, id := range []string{ids[1], ids[2], ids[3]} {
			if after[id] != before[id] {
				t.Errorf("aplicar mexeu na entrega de quem está na rua: %+v -> %+v", before[id], after[id])
			}
		}
		var pos map[string]int
		must(t, f, func(ctx context.Context, tx pgx.Tx) (err error) {
			pos, err = routing.StopPositions(ctx, tx, f.courierUA)
			return err
		})
		for i, st := range r.Stops {
			if pos[st.DeliveryID] != i+1 {
				t.Errorf("ordem gravada %v; esperava %d para %s", pos, i+1, st.DeliveryID)
			}
		}
	})
}

// Com entrega a caminho, a nova revisão grava a congelada na frente.
func TestReplanKeepsFrozenStopFirst(t *testing.T) {
	f := newFixture(t, "congela")
	list := readyOrders(t, f, 2)
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		for i, o := range list {
			d, err := deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, f.courierA.ID, 1)
			if err != nil {
				return err
			}
			if d, err = deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
				return err
			}
			if i == 0 {
				if _, err = deliveries.Depart(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
					return err
				}
			}
		}
		return nil
	})
	plan := storePlan(t, f, nil)
	if err := applyPlan(t, f, plan.ID); err != nil {
		t.Fatalf("aplicar: %v", err)
	}
	var pos map[string]int
	must(t, f, func(ctx context.Context, tx pgx.Tx) (err error) {
		pos, err = routing.StopPositions(ctx, tx, f.courierUA)
		return err
	})
	if pos[list[0].DeliveryID] != 1 || pos[list[1].DeliveryID] != 2 {
		t.Fatalf("ordem gravada: %v", pos)
	}
	got := deliveriesOf(t, f, list)
	if got[list[0].DeliveryID].Status != deliveries.StatusInTransit || got[list[1].DeliveryID].Status != deliveries.StatusPickedUp {
		t.Errorf("aplicar mudou o estado das entregas: %+v", got)
	}
}

// Cada passo do entregador entre o cálculo e a aplicação recusa a proposta inteira.
func TestReplanRejectedWhenCourierMoves(t *testing.T) {
	cases := map[string]func(ctx context.Context, tx pgx.Tx, f fixture, d map[string]deliveries.Delivery, ids []string) error{
		"saiu para outra entrega": func(ctx context.Context, tx pgx.Tx, f fixture, d map[string]deliveries.Delivery, ids []string) error {
			_, err := deliveries.Depart(ctx, tx, f.courierUA, ids[1], d[ids[1]].Version)
			return err
		},
		"coletou a que estava fora do cálculo": func(ctx context.Context, tx pgx.Tx, f fixture, d map[string]deliveries.Delivery, ids []string) error {
			_, err := deliveries.PickUp(ctx, tx, f.courierUA, ids[3], d[ids[3]].Version)
			return err
		},
		"concluiu a congelada": func(ctx context.Context, tx pgx.Tx, f fixture, d map[string]deliveries.Delivery, ids []string) error {
			_, err := deliveries.Complete(ctx, tx, f.courierUA, ids[0], d[ids[0]].Version)
			return err
		},
	}
	for name, step := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, "passo")
			list := readyOrders(t, f, 4)
			ids := []string{list[0].DeliveryID, list[1].DeliveryID, list[2].DeliveryID, list[3].DeliveryID}
			must(t, f, func(ctx context.Context, tx pgx.Tx) error {
				for i, id := range ids {
					d, err := deliveries.Assign(ctx, tx, f.ownerID, id, f.courierA.ID, 1)
					if err != nil {
						return err
					}
					if i == 3 {
						continue // atribuída, ainda no estabelecimento: fica fora do cálculo
					}
					if d, err = deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
						return err
					}
					if i == 0 {
						if _, err = deliveries.Depart(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
							return err
						}
					}
				}
				return nil
			})
			plan := storePlan(t, f, nil)
			if len(plan.Routes) != 1 {
				t.Fatalf("proposta: %+v", plan)
			}
			before := deliveriesOf(t, f, list)
			must(t, f, func(ctx context.Context, tx pgx.Tx) error { return step(ctx, tx, f, before, ids) })
			if err := applyPlan(t, f, plan.ID); !errors.Is(err, apperr.ErrConflict) {
				t.Fatalf("esperava conflito, veio %v", err)
			}
			if countRoutes(t, f, "active") != 0 {
				t.Error("a recusa deixou rota gravada")
			}
		})
	}
}
