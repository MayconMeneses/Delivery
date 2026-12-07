// Comando api sobe o servidor HTTP. Configuração por variáveis de ambiente:
//
//	DELIVERY_APP_DSN          DSN do papel delivery_app (obrigatória)
//	DELIVERY_ADDR             endereço de escuta (padrão 127.0.0.1:8080)
//	DELIVERY_COOKIE_SECURE    "1" para cookie Secure (obrigatório fora de localhost)
//	DELIVERY_COOKIE_NAME      padrão "session"; com Secure use "__Host-session"
//	DELIVERY_ALLOWED_ORIGINS  origens do painel separadas por vírgula
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/api"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/httpapi"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	dsn := os.Getenv("DELIVERY_APP_DSN")
	if dsn == "" {
		log.Error("DELIVERY_APP_DSN não definida")
		os.Exit(1)
	}
	addr := os.Getenv("DELIVERY_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	origins := map[string]bool{}
	for _, o := range strings.Split(os.Getenv("DELIVERY_ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins[o] = true
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Error("conectar ao banco", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	h := httpapi.New(httpapi.Config{
		Auth:           auth.New(pool),
		CookieName:     os.Getenv("DELIVERY_COOKIE_NAME"),
		CookieSecure:   os.Getenv("DELIVERY_COOKIE_SECURE") == "1",
		AllowedOrigins: origins,
		Health:         pool.Ping,
		OpenAPI:        api.OpenAPI,
		Logger:         log,
	})
	srv := &http.Server{
		Addr: addr, Handler: h,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("api ouvindo", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("servidor", "err", err)
		os.Exit(1)
	}
}
