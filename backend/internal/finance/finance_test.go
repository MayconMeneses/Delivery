package finance

import (
	"encoding/json"
	"os"
	"testing"
)

// Os mesmos casos rodam no app (src/lib/payment.test.ts).
func TestValidateSharedCases(t *testing.T) {
	raw, err := os.ReadFile("../../api/payment-validation-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct {
			Name    string  `json:"name"`
			Payment Payment `json:"payment"`
			Valid   bool    `json:"valid"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &f); err != nil || len(f.Cases) < 10 {
		t.Fatalf("casos: %v (%d)", err, len(f.Cases))
	}
	for _, c := range f.Cases {
		if got := c.Payment.Validate() == nil; got != c.Valid {
			t.Errorf("%s: válido = %v, esperado %v", c.Name, got, c.Valid)
		}
	}
}
