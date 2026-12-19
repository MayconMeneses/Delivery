package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/internal/auth"
)

// hungDB aceita conexões e nunca responde: é o banco travado do ensaio de resiliência
// (contêiner pausado). Antes do prazo por requisição, a API ficava presa indefinidamente.
func hungDB(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c) // segura a conexão aberta, sem responder
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	return "postgres://u:p@" + ln.Addr().String() + "/db?sslmode=disable&connect_timeout=0"
}

func TestHungDatabaseAnswers503WithinDeadline(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), hungDB(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	srv := httptest.NewServer(New(Config{Auth: auth.New(pool), RequestTimeout: 300 * time.Millisecond}))
	t.Cleanup(srv.Close)
	client := &http.Client{Timeout: 5 * time.Second}

	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/api/v1/me", ""},
		{"POST", "/api/v1/customers", `{"name":"x","phone":"88999990000"}`},
		{"POST", "/api/v1/auth/login", `{"email":"a@b.invalid","password":"x"}`},
	} {
		req, _ := http.NewRequest(tc.method, srv.URL+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Protection", "1")
		req.Header.Set("Idempotency-Key", "k-"+tc.path)
		req.AddCookie(&http.Cookie{Name: "session", Value: "qualquer"})
		start := time.Now()
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: a API ficou presa com o banco travado: %v", tc.method, tc.path, err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusServiceUnavailable || res.Header.Get("Retry-After") == "" {
			t.Fatalf("%s %s: esperava 503 com Retry-After, veio %d", tc.method, tc.path, res.StatusCode)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("%s %s: demorou %v (prazo de 300 ms)", tc.method, tc.path, d)
		}
	}
}
