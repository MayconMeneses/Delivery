package scenarios

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/platform/db"
	"github.com/delivery/backend/internal/tenancy"
)

const newTestPassword = "outra-senha-ficticia-456"

func changeBody(current, next string) map[string]string {
	return map[string]string{"current_password": current, "new_password": next}
}

func sessionCookie(r resp) string {
	for _, c := range (&http.Response{Header: r.h}).Cookies() {
		if c.Name == "session" {
			return c.Value
		}
	}
	return ""
}

func alive(svc *auth.Service, token string) error {
	return svc.InSession(context.Background(), token, access.SessionsSelf,
		func(context.Context, pgx.Tx, auth.Principal) error { return nil })
}

func TestHTTPChangePassword(t *testing.T) {
	f := newFixture(t, "troca-senha")
	srv := newAPI(t, nil)
	const path = "/api/v1/auth/password"

	expect(t, newClient(t, srv).do("POST", path, changeBody(testPassword, newTestPassword), "", nil), 401, "sem sessão")

	c, other := newClient(t, srv), newClient(t, srv)
	first := c.login(f.ownerEmail, testPassword)
	expect(t, first, 200, "login")
	oldToken := sessionCookie(first)
	expect(t, other.login(f.ownerEmail, testPassword), 200, "login em outro aparelho")
	courier := newClient(t, srv)
	expect(t, courier.login(f.courierEmailA, testPassword), 200, "login do entregador")

	for name, tc := range map[string]struct {
		body map[string]string
		want string
	}{
		"senha atual errada": {changeBody("senha-errada-000", newTestPassword), "não confere"},
		"sem senha atual":    {changeBody("", newTestPassword), "informe a senha atual"},
		"senha nova curta":   {changeBody(testPassword, "curta"), "pelo menos 10"},
		"senha nova igual":   {changeBody(testPassword, testPassword), "diferente da atual"},
	} {
		r := c.do("POST", path, tc.body, "", nil)
		expect(t, r, 422, name)
		if !strings.Contains(string(r.body), tc.want) {
			t.Errorf("%s: mensagem inesperada: %s", name, r.body)
		}
	}
	expect(t, c.do("GET", "/api/v1/me", nil, "", nil), 200, "sessão continua depois das recusas")
	expect(t, other.do("GET", "/api/v1/me", nil, "", nil), 200, "outra sessão continua depois das recusas")

	r := c.do("POST", path, changeBody(testPassword, newTestPassword), "", nil)
	expect(t, r, 204, "troca")
	sc := r.h.Get("Set-Cookie")
	if !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Strict") {
		t.Fatalf("cookie renovado sem HttpOnly/SameSite=Strict")
	}
	if tok := sessionCookie(r); tok == "" || tok == oldToken {
		t.Fatal("o token da sessão atual não foi renovado")
	}
	expect(t, c.do("GET", "/api/v1/me", nil, "", nil), 200, "sessão atual continua")
	expect(t, other.do("GET", "/api/v1/me", nil, "", nil), 401, "outro aparelho caiu")
	expect(t, courier.do("GET", "/api/v1/me", nil, "", nil), 200, "sessão de outra pessoa não é afetada")
	if err := alive(auth.New(appPool), oldToken); !errors.Is(err, apperr.ErrUnauthenticated) {
		t.Fatalf("o cookie antigo ainda vale: %v", err)
	}

	expect(t, newClient(t, srv).login(f.ownerEmail, testPassword), 401, "senha antiga")
	expect(t, newClient(t, srv).login(f.ownerEmail, newTestPassword), 200, "senha nova")

	// A auditoria registra a troca, sem nenhuma senha nem hash.
	if err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		var dump string
		if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(string_agg(row_to_json(a)::text, ' '), '')
			FROM app.audit_log a WHERE action = 'user.password_changed'`).Scan(&n, &dump); err != nil {
			return err
		}
		if n != 1 || strings.Contains(dump, testPassword) || strings.Contains(dump, newTestPassword) || strings.Contains(dump, "argon2") {
			t.Errorf("auditoria inesperada: %d registro(s)", n)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Quem tem acesso a dois estabelecimentos perde as sessões dos dois.
func TestChangePasswordRevokesEveryTenant(t *testing.T) {
	ctx := context.Background()
	a, b := newFixture(t, "senha-a"), newFixture(t, "senha-b")
	if err := in(t, b.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		return tenancy.AddMember(ctx, tx, b.ownerID, a.ownerID, "manager")
	}); err != nil {
		t.Fatal(err)
	}
	svc := auth.New(appPool)
	enter := func(tenant string) string {
		r, err := svc.Login(ctx, auth.LoginInput{Email: a.ownerEmail, Password: testPassword, TenantID: tenant, IP: uniqueIP()})
		if err != nil {
			t.Fatal(err)
		}
		return r.Token
	}
	inA, inB := enter(a.tenantID), enter(b.tenantID)
	bOwner := login(t, svc, b.ownerEmail).Token

	res, err := svc.ChangePassword(ctx, inA, testPassword, newTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	if res.Principal.TenantID != a.tenantID {
		t.Fatalf("a sessão mudou de estabelecimento: %+v", res.Principal)
	}
	if err := alive(svc, res.Token); err != nil {
		t.Fatalf("sessão atual: %v", err)
	}
	if err := alive(svc, inB); !errors.Is(err, apperr.ErrUnauthenticated) {
		t.Fatalf("a sessão no outro estabelecimento sobreviveu: %v", err)
	}
	if err := alive(svc, bOwner); err != nil {
		t.Fatalf("a sessão de outra pessoa caiu: %v", err)
	}
}

func TestChangePasswordThrottle(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "senha-limite")
	svc := auth.New(appPool)
	tok := login(t, svc, f.ownerEmail).Token
	for i := range svc.EmailLimit {
		if _, err := svc.ChangePassword(ctx, tok, "senha-errada-000", newTestPassword); !errors.Is(err, apperr.ErrInvalid) {
			t.Fatalf("tentativa %d: %v", i+1, err)
		}
	}
	// Passado o limite, nem a senha certa entra.
	if _, err := svc.ChangePassword(ctx, tok, testPassword, newTestPassword); !errors.Is(err, apperr.ErrRateLimited) {
		t.Fatalf("esperava limite de tentativas, veio %v", err)
	}
	// O limite da troca não trava o login do dono.
	login(t, svc, f.ownerEmail)
}

// Login com a senha antiga que já passou da conferência não pode terminar depois da troca.
func TestLoginRacingPasswordChange(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "senha-corrida")
	svc := auth.New(appPool)
	hash, err := access.HashPassword(newTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	if err := db.InTenant(ctx, appPool, f.dispatcher, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE app.users SET password_hash = $2 WHERE id = $1`, f.ownerID, hash); err != nil {
			return err
		}
		go func() {
			_, err := svc.Login(ctx, auth.LoginInput{Email: f.ownerEmail, Password: testPassword, IP: uniqueIP()})
			done <- err
		}()
		select {
		case err := <-done:
			t.Fatalf("o login não esperou a troca em andamento: %v", err)
		case <-time.After(time.Second):
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, apperr.ErrUnauthenticated) {
		t.Fatalf("login com a senha antiga: esperava recusa, veio %v", err)
	}
}

// Duas sessões trocando ao mesmo tempo: uma vence, a outra cai, sem impasse no banco.
func TestConcurrentPasswordChanges(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "senha-dupla")
	svc := auth.New(appPool)
	toks := []string{login(t, svc, f.ownerEmail).Token, login(t, svc, f.ownerEmail).Token}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range toks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = svc.ChangePassword(ctx, toks[i], testPassword, newTestPassword)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, apperr.ErrUnauthenticated) {
			t.Errorf("a troca perdedora deveria achar a sessão encerrada, veio %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("esperava exatamente uma troca, foram %d", ok)
	}
}
