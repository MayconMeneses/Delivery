package scenarios

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/api"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/httpapi"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/ids"
)

type newLink struct {
	Code          string `json:"code"`
	StoreName     string `json:"store_name"`
	CustomerPhone string `json:"customer_phone"`
}

const publicStatus = "/api/v1/public/order-status"

func makeLink(t *testing.T, c *client, orderID string) newLink {
	t.Helper()
	r := c.do("POST", "/api/v1/orders/"+orderID+"/links", nil, "", nil)
	expect(t, r, 200, "gerar link")
	var l newLink
	r.json(t, &l)
	return l
}

func openLink(c *client, code string) resp {
	return c.do("POST", publicStatus, map[string]string{"code": code}, "", nil)
}

// sameMiss exige o 404 padrão: a resposta não pode revelar por que o link não abre.
func sameMiss(t *testing.T, c *client, code, what string) {
	t.Helper()
	want := openLink(c, strings.Repeat("A", 32)) // bem formado e inexistente
	got := openLink(c, code)
	if got.status != 404 || want.status != 404 || !bytes.Equal(got.body, want.body) {
		t.Fatalf("%s: esperava o mesmo 404 de um link inexistente (%s), veio %d: %s", what, want.body, got.status, got.body)
	}
}

func TestOrderLinkShowsOnlyStoreAndStatus(t *testing.T) {
	f := newFixture(t, "link")
	srv := newAPI(t, nil)
	owner, anon := newClient(t, srv), newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login")

	l := makeLink(t, owner, f.order.ID)
	if len(l.Code) < 22 || l.CustomerPhone != "11999990000" || !strings.HasPrefix(l.StoreName, "Teste link") {
		t.Fatalf("resposta da criação inesperada: %+v", l)
	}
	r := openLink(anon, l.Code)
	expect(t, r, 200, "abrir o link sem login")
	var got map[string]any
	r.json(t, &got)
	if len(got) != 2 || got["store_name"] != l.StoreName || got["status"] != "received" {
		t.Fatalf("a página pública só pode ter loja e situação: %s", r.body)
	}
	if r.h.Get("Set-Cookie") != "" || r.h.Get("Cache-Control") != "no-store" {
		t.Fatalf("cabeçalhos da consulta pública: %v", r.h)
	}

	// A situação acompanha o pedido.
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := orders.Advance(ctx, tx, f.ownerID, f.order.ID, "preparing", f.order.Version)
		return err
	})
	if r = openLink(anon, l.Code); !strings.Contains(string(r.body), `"preparing"`) {
		t.Fatalf("situação não acompanhou o pedido: %s", r.body)
	}

	for what, code := range map[string]string{
		"vazio": "", "curto": "abc", "número do pedido": f.order.ID, "um caractere a mais": l.Code + "A",
		"injeção": "' OR 1=1 --", "hash em vez do código": hashOf(l.Code),
	} {
		sameMiss(t, anon, code, what)
	}
}

func TestOrderLinkRevokedAndExpired(t *testing.T) {
	f := newFixture(t, "link-fim")
	srv := newAPI(t, nil)
	owner, anon := newClient(t, srv), newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login")

	// Dois links valem ao mesmo tempo; cancelar derruba os dois e gerar outro volta a funcionar.
	a, b := makeLink(t, owner, f.order.ID), makeLink(t, owner, f.order.ID)
	expect(t, openLink(anon, a.Code), 200, "primeiro link continua valendo")
	expect(t, openLink(anon, b.Code), 200, "segundo link")
	r := owner.do("POST", "/api/v1/orders/"+f.order.ID+"/links/revoke", nil, "", nil)
	expect(t, r, 200, "cancelar links")
	if !strings.Contains(string(r.body), `"revoked":2`) {
		t.Fatalf("esperava 2 links cancelados: %s", r.body)
	}
	sameMiss(t, anon, a.Code, "cancelado (primeiro)")
	sameMiss(t, anon, b.Code, "cancelado (segundo)")
	c := makeLink(t, owner, f.order.ID)
	expect(t, openLink(anon, c.Code), 200, "link novo depois do cancelamento")

	// Teto de 48 horas com o pedido ainda aberto.
	expect(t, openLink(anon, agedLink(t, f, f.order.ID, 47)), 200, "link com 47 horas")
	sameMiss(t, anon, agedLink(t, f, f.order.ID, 49), "link com 49 horas")
	exp := makeLink(t, owner, f.order.ID)
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		// A aplicação não pode esticar nem encurtar a validade: o banco recusa.
		if _, err := tx.Exec(ctx, `SAVEPOINT s`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE app.order_links SET expires_at = now() WHERE code_hash = $1`, hashOf(exp.Code)); err == nil {
			t.Error("a aplicação conseguiu mudar a validade de um link")
		}
		_, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`)
		return err
	})

	// Cancelado: ainda abre por 2 horas, depois não; e não se gera link para pedido terminado.
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := orders.Cancel(ctx, tx, f.ownerID, f.order.ID, "teste", f.order.Version)
		return err
	})
	if r = openLink(anon, c.Code); r.status != 200 || !strings.Contains(string(r.body), `"cancelled"`) {
		t.Fatalf("logo depois de cancelar deveria mostrar cancelado: %d %s", r.status, r.body)
	}
	expect(t, owner.do("POST", "/api/v1/orders/"+f.order.ID+"/links", nil, "", nil), 409, "link de pedido cancelado")
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE app.orders SET cancelled_at = now() - interval '121 minutes' WHERE id = $1`, f.order.ID)
		return err
	})
	sameMiss(t, anon, c.Code, "2 horas depois de cancelado")
}

func TestOrderLinkAfterDelivery(t *testing.T) {
	f := newFixture(t, "link-entrega")
	srv := newAPI(t, nil)
	owner, anon := newClient(t, srv), newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login")

	finish := func(d deliveries.Delivery, minutes int) {
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE app.deliveries SET finished_at = now() - $2 * interval '1 minute' WHERE id = $1`, d.ID, minutes)
			return err
		})
	}
	status := func(code, want string) {
		t.Helper()
		if r := openLink(anon, code); r.status != 200 || !strings.Contains(string(r.body), `"`+want+`"`) {
			t.Fatalf("esperava %s, veio %d: %s", want, r.status, r.body)
		}
	}

	d := onTheWay(t, f)
	l := makeLink(t, owner, d.OrderID)
	status(l.Code, "out_for_delivery")
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := deliveries.Complete(ctx, tx, f.courierUA, d.ID, d.Version)
		return err
	})
	status(l.Code, "delivered")
	finish(d, 119)
	status(l.Code, "delivered")
	finish(d, 121)
	sameMiss(t, anon, l.Code, "2 horas depois de entregue")
	expect(t, owner.do("POST", "/api/v1/orders/"+d.OrderID+"/links", nil, "", nil), 409, "link de pedido entregue")

	// Entrega não realizada não é fim: a loja ainda vai resolver. Vale só o teto de 48 horas.
	d = onTheWay(t, f)
	l = makeLink(t, owner, d.OrderID)
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := deliveries.Fail(ctx, tx, f.courierUA, d.ID, d.Version, "cliente ausente")
		return err
	})
	finish(d, 300)
	status(l.Code, "delivery_failed")
	sameMiss(t, anon, agedLink(t, f, d.OrderID, 49), "entrega não realizada, link com 49 horas")
}

// O código só pode existir na resposta da criação: nem banco (reenvios, auditoria, link), nem registros.
func TestOrderLinkCodeIsNeverStoredOrLogged(t *testing.T) {
	f := newFixture(t, "link-segredo")
	var logs bytes.Buffer
	svc := auth.New(appPool)
	svc.IPLimit, svc.LinkLimit = 1_000_000, 1_000_000
	srv := httptest.NewServer(httpapi.New(httpapi.Config{Auth: svc, OpenAPI: api.OpenAPI,
		Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}))
	owner, anon := newClient(t, srv), newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login")
	// Mesmo mandando Idempotency-Key, a resposta não pode ser guardada.
	r := owner.do("POST", "/api/v1/orders/"+f.order.ID+"/links", nil, ids.New(), nil)
	expect(t, r, 200, "gerar link")
	var l newLink
	r.json(t, &l)
	expect(t, openLink(anon, l.Code), 200, "abrir")
	expect(t, owner.do("POST", "/api/v1/orders/"+f.order.ID+"/links/revoke", nil, "", nil), 200, "cancelar")
	expect(t, openLink(anon, l.Code), 404, "abrir cancelado")
	srv.Close() // espera as requisições terminarem antes de ler os registros

	if !strings.Contains(logs.String(), publicStatus) {
		t.Fatalf("o teste não está vendo os registros: %q", logs.String())
	}
	if strings.Contains(logs.String(), l.Code) || strings.Contains(logs.String(), hashOf(l.Code)) {
		t.Fatal("o código do link apareceu nos registros do servidor")
	}
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		for _, table := range []string{"idempotency_keys", "audit_log", "order_links"} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM app.`+table+` x WHERE to_jsonb(x)::text LIKE '%' || $1 || '%'`, l.Code).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("o código do link está gravado em %s", table)
			}
		}
		var created, revoked, withHash int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE action = 'order_link.created'),
			count(*) FILTER (WHERE action = 'order_link.revoked'),
			count(*) FILTER (WHERE to_jsonb(a)::text LIKE '%' || $1 || '%') FROM app.audit_log a`, hashOf(l.Code)).
			Scan(&created, &revoked, &withHash); err != nil {
			return err
		}
		if created != 1 || revoked != 1 || withHash != 0 {
			t.Errorf("auditoria: criados %d, cancelados %d, com hash %d", created, revoked, withHash)
		}
		return nil
	})
}

func TestOrderLinkTenantIsolation(t *testing.T) {
	a, b := newFixture(t, "link-a"), newFixture(t, "link-b")
	srv := newAPI(t, nil)
	ownerA, ownerB, anon := newClient(t, srv), newClient(t, srv), newClient(t, srv)
	expect(t, ownerA.login(a.ownerEmail, testPassword), 200, "login A")
	expect(t, ownerB.login(b.ownerEmail, testPassword), 200, "login B")

	l := makeLink(t, ownerA, a.order.ID)
	expect(t, ownerB.do("POST", "/api/v1/orders/"+a.order.ID+"/links", nil, "", nil), 404, "B gera link do pedido de A")
	expect(t, ownerB.do("POST", "/api/v1/orders/"+a.order.ID+"/links/revoke", nil, "", nil), 404, "B cancela link de A")
	expect(t, openLink(anon, l.Code), 200, "link de A segue valendo")

	must(t, b, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM app.order_links`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("B enxerga %d links de outro estabelecimento", n)
		}
		return nil
	})
	// Sem estabelecimento e sem nomear o hash, nenhuma linha aparece.
	var n int
	if err := appPool.QueryRow(context.Background(), `SELECT count(*) FROM app.order_links`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("sem contexto deveria ver 0 links: %d, %v", n, err)
	}
}

// Adivinhar tem limite por endereço; o limite não atrapalha link bom nem o login da loja.
func TestOrderLinkGuessLimit(t *testing.T) {
	f := newFixture(t, "link-limite")
	svc := auth.New(appPool)
	svc.IPLimit, svc.LinkLimit = 3, 3
	srv := httptest.NewServer(httpapi.New(httpapi.Config{Auth: svc, OpenAPI: api.OpenAPI,
		TrustedProxy: netip.MustParseAddr("127.0.0.1")}))
	t.Cleanup(srv.Close)
	ip := func() map[string]string { // endereço sorteado: o contador fica no banco entre execuções
		return map[string]string{"X-CSRF-Protection": "1",
			"X-Forwarded-For": fmt.Sprintf("2001:db8:%x:%x::1", rand.IntN(65536), rand.IntN(65536))}
	}
	from, other := ip(), ip()
	c := newClient(t, srv)
	login := map[string]string{"email": f.ownerEmail, "password": testPassword}
	expect(t, c.do("POST", "/api/v1/auth/login", login, "", other), 200, "login")
	l := makeLink(t, c, f.order.ID)

	anon := newClient(t, srv)
	try := func(code string, h map[string]string) int {
		return anon.do("POST", publicStatus, map[string]string{"code": code}, "", h).status
	}
	for i := 1; i <= 3; i++ {
		if got := try(strings.Repeat("A", 32), from); got != 404 {
			t.Fatalf("tentativa %d: esperava 404, veio %d", i, got)
		}
	}
	r := anon.do("POST", publicStatus, map[string]string{"code": strings.Repeat("A", 32)}, "", from)
	expect(t, r, 429, "quarta tentativa errada")
	if r.h.Get("Retry-After") == "" {
		t.Fatal("429 sem Retry-After")
	}
	if got := try("malformado", from); got != 429 {
		t.Fatalf("código malformado também conta: veio %d", got)
	}
	for i := 0; i < 5; i++ {
		if got := try(l.Code, from); got != 200 {
			t.Fatalf("link bom barrado pelo limite: %d", got)
		}
	}
	if got := try(strings.Repeat("A", 32), other); got != 404 {
		t.Fatalf("outro endereço não deveria estar limitado: %d", got)
	}
	expect(t, newClient(t, srv).do("POST", "/api/v1/auth/login", login, "", from), 200, "login do mesmo endereço")
}

func hashOf(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// agedLink grava um link criado há tantas horas, com a validade padrão de 48.
func agedLink(t *testing.T, f fixture, orderID string, hours int) string {
	t.Helper()
	b := make([]byte, 24)
	if _, err := crand.Read(b); err != nil {
		t.Fatal(err)
	}
	code := base64.RawURLEncoding.EncodeToString(b)
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO app.order_links (order_id, code_hash, created_by, created_at, expires_at)
			SELECT $1, $2, $3, c, c + interval '48 hours' FROM (SELECT now() - $4 * interval '1 hour' AS c) x`,
			orderID, hashOf(code), f.ownerID, hours)
		return err
	})
	return code
}
