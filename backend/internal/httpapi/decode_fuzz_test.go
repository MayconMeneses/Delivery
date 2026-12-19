package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/apperr"
)

// Qualquer corpo recebido: ou vira um único objeto válido, ou ErrInvalid. Nunca pânico,
// nunca outro tipo de erro (que viraria 500).
func FuzzDecode(f *testing.F) {
	f.Add([]byte(`{"customer_id":"a","address_id":"b","items":[{"description":"x","quantity":1,"unit_price_cents":100}],"payment_method":"pix"}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"items":null}`))
	f.Add([]byte(`{"x":1}`))
	f.Add([]byte(`{} {}`))
	f.Add([]byte(`[1,2]`))
	f.Add([]byte(`{"delivery_fee_cents":9223372036854775808}`))
	f.Add([]byte(""))
	f.Add([]byte(`{"notes":"a\u0000b"}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewReader(body))
		w := httptest.NewRecorder()
		var in orders.CreateInput
		err := decode(w, r, &in)
		if err != nil {
			if !errors.Is(err, apperr.ErrInvalid) {
				t.Fatalf("erro fora de ErrInvalid: %v", err)
			}
			return
		}
		out, err := json.Marshal(in)
		if err != nil {
			t.Fatalf("objeto aceito não re-serializa: %v", err)
		}
		if bytes.Contains(out, []byte(`\u0000`)) {
			t.Fatalf("objeto aceito com caractere nulo (o banco recusaria com erro 500): %s", out)
		}
	})
}

func TestDecodeRejectsOversizedBody(t *testing.T) {
	big := append([]byte(`{"notes":"`), bytes.Repeat([]byte("a"), maxBody+10)...)
	big = append(big, []byte(`"}`)...)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewReader(big))
	var in orders.CreateInput
	if err := decode(httptest.NewRecorder(), r, &in); !errors.Is(err, apperr.ErrInvalid) {
		t.Fatalf("corpo acima de 1 MiB: esperava ErrInvalid, veio %v", err)
	}
}
