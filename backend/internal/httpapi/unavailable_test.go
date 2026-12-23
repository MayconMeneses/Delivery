package httpapi

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// Só a perda do banco é passageira; defeito de consulta tem de continuar aparecendo como erro interno.
func TestUnavailableOnlyForLostDatabase(t *testing.T) {
	for code, want := range map[string]bool{
		"57P01": true, "57P02": true, "57P03": true,
		"57014": false, "42601": false, "42P01": false, "42501": false, "23505": false, "XX000": false,
	} {
		if got := unavailable(fmt.Errorf("ao ler: %w", &pgconn.PgError{Code: code})); got != want {
			t.Errorf("SQLSTATE %s: unavailable = %v, esperava %v", code, got, want)
		}
	}
	if unavailable(errors.New("defeito qualquer")) {
		t.Error("erro comum não pode virar 503")
	}
}
