package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/platform/db"
	"github.com/delivery/backend/internal/platform/ids"
)

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// Sem banco a execução FALHA, como nos cenários (NOT_RUN não pode parecer aprovação);
// DELIVERY_SKIP_DB=1 pula conscientemente.
func testDSN(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	migrator := envOr("DELIVERY_MIGRATOR_DSN", "postgres://delivery_migrator:dev_migrator_pw@localhost:5433/delivery_test?sslmode=disable")
	app := envOr("DELIVERY_APP_DSN", "postgres://delivery_app:dev_app_pw@localhost:5433/delivery_test?sslmode=disable")
	err := db.Migrate(ctx, migrator)
	if err != nil {
		if os.Getenv("DELIVERY_SKIP_DB") == "1" {
			t.Skipf("NOT_RUN: DELIVERY_SKIP_DB=1: %v", err)
		}
		t.Fatalf("banco indisponível: %v", err)
	}
	return app
}

func TestCreateTenant(t *testing.T) {
	ctx := context.Background()
	dsn := testDSN(t)
	email := "dono-" + ids.New()[:8] + "@teste.invalid"
	const pw = "senha-ficticia-do-teste"
	env := func(v map[string]string) func(string) string { return func(k string) string { return v[k] } }
	good := env(map[string]string{"DELIVERY_APP_DSN": dsn, "DELIVERY_OWNER_PASSWORD": pw})
	args := []string{"create", "-name", "Pizzaria Teste", "-owner-email", strings.ToUpper(email), "-owner-name", "Dona Teste"}

	var out bytes.Buffer
	if err := run(ctx, args, good, &out); err != nil {
		t.Fatalf("criar: %v", err)
	}
	if strings.Contains(out.String(), pw) {
		t.Fatal("a senha apareceu na saída")
	}
	if !strings.Contains(out.String(), email) {
		t.Fatalf("saída sem o e-mail normalizado: %q", out.String())
	}

	// O dono entra com a senha e é proprietário do estabelecimento novo.
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	a := auth.New(pool)
	// IP próprio do teste: o limite de tentativas por IP é compartilhado com os outros pacotes que rodam junto.
	res, err := a.Login(ctx, auth.LoginInput{Email: email, Password: pw, IP: "teste-" + ids.New()[:8]})
	if err != nil {
		t.Fatalf("login do dono: %v", err)
	}
	if res.Principal.Role != "owner" || !strings.Contains(out.String(), res.Principal.TenantID) {
		t.Fatalf("esperava proprietário do estabelecimento criado, veio %+v", res.Principal)
	}

	// Rodar de novo com o mesmo e-mail não cria outro estabelecimento.
	if err := run(ctx, args, good, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "já existe") {
		t.Fatalf("e-mail repetido deveria ser recusado, veio %v", err)
	}

	refused := []struct {
		name string
		args []string
		env  func(string) string
		want string
	}{
		{"senha curta", args, env(map[string]string{"DELIVERY_APP_DSN": dsn, "DELIVERY_OWNER_PASSWORD": "curta12345"}), "pelo menos 12"},
		{"sem senha", args, env(map[string]string{"DELIVERY_APP_DSN": dsn}), "DELIVERY_OWNER_PASSWORD"},
		{"sem banco", args, env(map[string]string{"DELIVERY_OWNER_PASSWORD": pw}), "DELIVERY_APP_DSN"},
		{"senha na linha de comando", append(append([]string{}, args...), pw), good, "não vai na linha de comando"},
		{"sem nome", []string{"create", "-owner-email", email, "-owner-name", "X"}, good, "uso:"},
		{"sem subcomando", nil, good, "uso:"},
		{"e-mail inválido", []string{"create", "-name", "X", "-owner-email", "sem-arroba", "-owner-name", "X"}, good, "e-mail"},
	}
	for _, c := range refused {
		err := run(ctx, c.args, c.env, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: esperava erro com %q, veio %v", c.name, c.want, err)
		}
		if err != nil && strings.Contains(err.Error(), pw) {
			t.Errorf("%s: a senha apareceu no erro", c.name)
		}
	}
}

// O proprietário que esqueceu a senha: o operador troca, a antiga para de valer e as sessões caem.
func TestResetOwner(t *testing.T) {
	ctx := context.Background()
	dsn := testDSN(t)
	email := "dono-" + ids.New()[:8] + "@teste.invalid"
	const pw, next = "senha-ficticia-do-teste", "senha-ficticia-nova"
	env := func(pw string) func(string) string {
		v := map[string]string{"DELIVERY_APP_DSN": dsn, "DELIVERY_OWNER_PASSWORD": pw}
		return func(k string) string { return v[k] }
	}
	if err := run(ctx, []string{"create", "-name", "Loja", "-owner-email", email, "-owner-name", "Dona"}, env(pw), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	a := auth.New(pool)
	login := func(pw string) (auth.LoginResult, error) {
		return a.Login(ctx, auth.LoginInput{Email: email, Password: pw, IP: "teste-" + ids.New()[:8]})
	}
	before, err := login(pw)
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := run(ctx, []string{"reset-owner", "-login", email}, env(next), &out); err != nil {
		t.Fatalf("trocar: %v", err)
	}
	if strings.Contains(out.String(), next) {
		t.Fatal("a senha apareceu na saída")
	}
	if _, err := login(pw); err == nil {
		t.Fatal("a senha antiga ainda entra")
	}
	if _, err := login(next); err != nil {
		t.Fatalf("a senha nova não entra: %v", err)
	}
	if err := a.Logout(ctx, before.Token); err == nil {
		t.Fatal("a sessão antiga continuou valendo")
	}
	for name, args := range map[string][]string{
		"login inexistente": {"reset-owner", "-login", "ninguem-" + ids.New()[:8] + "@teste.invalid"},
		"sem login":         {"reset-owner"},
	} {
		if err := run(ctx, args, env(next), &bytes.Buffer{}); err == nil {
			t.Fatalf("%s deveria falhar", name)
		}
	}
	if err := run(ctx, []string{"reset-owner", "-login", email}, env("curta"), &bytes.Buffer{}); err == nil {
		t.Fatal("senha curta deveria ser recusada")
	}
}
