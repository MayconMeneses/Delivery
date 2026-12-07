package orders

import (
	"errors"
	"math"
	"testing"

	"github.com/delivery/backend/internal/platform/apperr"
)

func TestSubtotal(t *testing.T) {
	got, err := Subtotal([]Item{{"a", 2, 2590}, {"b", 1, 0}})
	if err != nil || got != 5180 {
		t.Fatalf("subtotal = %d, %v", got, err)
	}
	cases := map[string][]Item{
		"vazio":          nil,
		"qtd zero":       {{"a", 0, 100}},
		"preço negativo": {{"a", 1, -1}},
		"sem descrição":  {{" ", 1, 1}},
		"overflow":       {{"a", 2, math.MaxInt64}},
		"overflow soma":  {{"a", 1, math.MaxInt64}, {"b", 1, 1}},
	}
	for name, items := range cases {
		if _, err := Subtotal(items); !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("%s: esperava ErrInvalid, veio %v", name, err)
		}
	}
}

func TestCanAdvance(t *testing.T) {
	if !CanAdvance(StatusReceived, StatusPreparing) || !CanAdvance(StatusPreparing, StatusReady) || !CanAdvance(StatusReceived, StatusReady) {
		t.Fatal("transições de cozinha válidas recusadas")
	}
	for _, p := range [][2]string{{StatusReady, StatusReceived}, {StatusReady, StatusDelivered}, {StatusCancelled, StatusReady}, {StatusOutForDelivery, StatusReady}} {
		if CanAdvance(p[0], p[1]) {
			t.Errorf("não deveria permitir %s -> %s", p[0], p[1])
		}
	}
}
