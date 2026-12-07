package orders

import (
	"errors"
	"math/big"
	"testing"

	"github.com/delivery/backend/internal/platform/apperr"
)

// Subtotal nunca transborda em silêncio: ou devolve exatamente a soma (conferida
// em aritmética de precisão arbitrária), ou recusa com ErrInvalid.
func FuzzSubtotal(f *testing.F) {
	f.Add(int32(1), int64(100), int32(2), int64(250))
	f.Add(int32(2147483647), int64(9223372036854775807), int32(1), int64(1))
	f.Add(int32(0), int64(-1), int32(1), int64(0))
	f.Fuzz(func(t *testing.T, q1 int32, p1 int64, q2 int32, p2 int64) {
		items := []Item{{Description: "a", Quantity: q1, UnitPriceCents: p1}, {Description: "b", Quantity: q2, UnitPriceCents: p2}}
		got, err := Subtotal(items)
		if err != nil {
			if !errors.Is(err, apperr.ErrInvalid) {
				t.Fatalf("erro inesperado: %v", err)
			}
			return
		}
		want := new(big.Int)
		for _, it := range items {
			if it.Quantity <= 0 || it.UnitPriceCents < 0 {
				t.Fatalf("aceitou item inválido: %+v", it)
			}
			want.Add(want, new(big.Int).Mul(big.NewInt(int64(it.Quantity)), big.NewInt(it.UnitPriceCents)))
		}
		if !want.IsInt64() || want.Int64() != got {
			t.Fatalf("subtotal %d diferente da soma exata %s", got, want)
		}
	})
}
