package access

import (
	"strings"
	"testing"
)

func TestPasswordHashAndVerify(t *testing.T) {
	h, err := HashPassword("senha-ficticia-123")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("formato inesperado: %s", h)
	}
	if ok, err := VerifyPassword("senha-ficticia-123", h); err != nil || !ok {
		t.Fatalf("senha correta recusada: %v", err)
	}
	if ok, _ := VerifyPassword("senha-errada-123", h); ok {
		t.Fatal("senha errada aceita")
	}
	h2, _ := HashPassword("senha-ficticia-123")
	if h == h2 {
		t.Fatal("salt repetido")
	}
	if _, err := HashPassword("curta"); err == nil {
		t.Fatal("senha curta aceita")
	}
}
