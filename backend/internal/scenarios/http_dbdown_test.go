package scenarios

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/platform/ids"
)

// cutProxy repassa conexões ao banco e, em cut, derruba todas sem aviso (queda de rede ou do contêiner).
type cutProxy struct {
	ln    net.Listener
	mu    sync.Mutex
	conns []net.Conn
}

func newCutProxy(t *testing.T, network, target string) *cutProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &cutProxy{ln: ln}
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial(network, target)
			if err != nil {
				in.Close()
				continue
			}
			p.mu.Lock()
			p.conns = append(p.conns, in, out)
			p.mu.Unlock()
			go func() { _, _ = io.Copy(out, in); out.Close() }()
			go func() { _, _ = io.Copy(in, out); in.Close() }()
		}
	}()
	t.Cleanup(func() { ln.Close(); p.cut() })
	return p
}

func (p *cutProxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		c.Close()
	}
	p.conns = nil
}

// Conexão perdida no meio da consulta é falha passageira: 503 com Retry-After, não 500.
// E a mesma requisição funciona assim que o banco volta.
func TestHTTPDatabaseLostMidQueryAnswers503(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "http-dbdown")

	for _, tc := range []struct {
		name string
		lose func(t *testing.T, app string, p *cutProxy)
	}{
		{"banco encerra a conexão (57P01)", func(t *testing.T, app string, _ *cutProxy) {
			var n int
			if err := appPool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE pg_terminate_backend(pid))
				FROM pg_stat_activity WHERE application_name = $1`, app).Scan(&n); err != nil || n == 0 {
				t.Fatalf("encerrar conexão: n=%d err=%v", n, err)
			}
		}},
		{"conexão cai sem aviso", func(_ *testing.T, _ string, p *cutProxy) { p.cut() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := "queda-" + ids.New()[:8]
			cfg := appPool.Config() // cópia
			cc := cfg.ConnConfig
			network, target := pgconn.NetworkAddress(cc.Host, cc.Port)
			proxy := newCutProxy(t, network, target)
			addr := proxy.ln.Addr().(*net.TCPAddr)
			cc.Host, cc.Port, cc.Fallbacks = "127.0.0.1", uint16(addr.Port), nil
			cc.RuntimeParams["application_name"] = app
			pool, err := pgxpool.NewWithConfig(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(pool.Close)
			c := newClient(t, newAPI(t, auth.New(pool)))
			expect(t, c.login(f.ownerEmail, "senha-ficticia-123"), http.StatusOK, "login")

			// Segura o vínculo do dono: a requisição fica parada dentro da consulta.
			lock, err := appPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lock.Rollback(ctx) }()
			if err := lockMembership(ctx, lock, f); err != nil {
				t.Fatal(err)
			}
			done := make(chan resp, 1)
			go func() { done <- c.do("GET", "/api/v1/me", nil, "", nil) }()
			waitFor(t, "a requisição parar na trava", func() bool {
				var n int
				err := appPool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
					WHERE application_name = $1 AND wait_event_type = 'Lock'`, app).Scan(&n)
				return err == nil && n == 1
			})
			tc.lose(t, app, proxy)

			var r resp
			select {
			case r = <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("a API ficou presa depois de perder o banco")
			}
			expect(t, r, http.StatusServiceUnavailable, "consulta interrompida")
			if r.code(t) != "unavailable" || r.h.Get("Retry-After") == "" {
				t.Fatalf("esperava code unavailable com Retry-After: %s %v", r.body, r.h)
			}

			if err := lock.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			expect(t, c.do("GET", "/api/v1/me", nil, "", nil), http.StatusOK, "nova tentativa com o banco de volta")
		})
	}
}

func lockMembership(ctx context.Context, tx pgx.Tx, f fixture) error {
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true), set_config('app.user_id', $2, true)`,
		f.tenantID, f.ownerID); err != nil {
		return err
	}
	var id string
	return tx.QueryRow(ctx, `SELECT user_id::text FROM app.memberships WHERE tenant_id = $1 AND user_id = $2 FOR UPDATE`,
		f.tenantID, f.ownerID).Scan(&id)
}
