package live

import (
	"testing"
)

func recv(s *Sub) []Wire {
	var out []Wire
	for {
		select {
		case w, ok := <-s.C:
			if !ok {
				return out
			}
			out = append(out, w)
		default:
			return out
		}
	}
}

func TestPublishRespectsTenantAndCourier(t *testing.T) {
	h := NewHub(nil)
	staffA, _ := h.Subscribe("A", "u1", "")
	staffB, _ := h.Subscribe("B", "u2", "")
	courier1, _ := h.Subscribe("A", "u3", "c1")
	courier2, _ := h.Subscribe("A", "u4", "c2")

	h.Publish(Event{V: 1, ID: 1, Tenant: "A", Type: "order.created", Entity: "order", EntityID: "o1"})
	h.Publish(Event{V: 1, ID: 2, Tenant: "A", Type: "delivery.assigned", Entity: "delivery", Couriers: []string{"c1"}})
	h.Publish(Event{V: 1, ID: 3, Tenant: "A", Type: "route_plan.applied", Entity: "route_plan"})
	h.Publish(Event{V: 1, ID: 4, Tenant: "B", Type: "order.created", Entity: "order"})

	ids := func(ws []Wire) (out []int64) {
		for _, w := range ws {
			out = append(out, w.ID)
		}
		return
	}
	check := func(name string, got, want []int64) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s recebeu %v, esperava %v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s recebeu %v, esperava %v", name, got, want)
			}
		}
	}
	check("loja A", ids(recv(staffA)), []int64{1, 2, 3})
	check("loja B", ids(recv(staffB)), []int64{4})
	check("entregador c1", ids(recv(courier1)), []int64{2, 3})
	check("entregador c2", ids(recv(courier2)), []int64{3})
}

func TestSlowClientIsDroppedWithoutBlocking(t *testing.T) {
	h := NewHub(nil)
	slow, _ := h.Subscribe("A", "u1", "")
	fast, _ := h.Subscribe("A", "u2", "")
	for i := range buffer + 1 {
		h.Publish(Event{V: 1, ID: int64(i + 1), Tenant: "A", Type: "order.created", Entity: "order"})
		recv(fast)
	}
	got := recv(slow)
	if len(got) != buffer {
		t.Fatalf("cliente lento recebeu %d avisos antes de cair", len(got))
	}
	if _, ok := <-slow.C; ok {
		t.Fatal("cliente lento continua inscrito")
	}
	h.Publish(Event{V: 1, ID: 999, Tenant: "A", Type: "order.created", Entity: "order"})
	if w := recv(fast); len(w) != 1 || w[0].ID != 999 {
		t.Fatalf("o cliente rápido parou de receber: %v", w)
	}
}

func TestPerUserLimitAndResync(t *testing.T) {
	h := NewHub(nil)
	var subs []*Sub
	for range maxPerUser {
		s, err := h.Subscribe("A", "u1", "")
		if err != nil {
			t.Fatal(err)
		}
		subs = append(subs, s)
	}
	if _, err := h.Subscribe("A", "u1", ""); err != ErrTooMany {
		t.Fatalf("limite por usuário não aplicado: %v", err)
	}
	h.Unsubscribe(subs[0])
	if _, err := h.Subscribe("A", "u1", ""); err != nil {
		t.Fatalf("vaga liberada não reaproveitada: %v", err)
	}
	h.Broadcast(Resync)
	if w := recv(subs[1]); len(w) != 1 || w[0].Type != "resync" {
		t.Fatalf("resync não chegou: %v", w)
	}
}
