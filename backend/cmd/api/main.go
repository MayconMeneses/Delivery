// Comando api sobe o servidor HTTP. Configuração por variáveis de ambiente:
//
//	DELIVERY_APP_DSN          DSN do papel delivery_app (obrigatória)
//	DELIVERY_ADDR             endereço de escuta (padrão 127.0.0.1:8080)
//	DELIVERY_COOKIE_SECURE    "1" para cookie Secure (obrigatório fora de localhost)
//	DELIVERY_COOKIE_NAME      padrão "session"; com Secure use "__Host-session"
//	DELIVERY_ALLOWED_ORIGINS  origens do painel separadas por vírgula
//	DELIVERY_TRUSTED_PROXY    IP do proxy HTTPS (opcional; só dele vale o X-Forwarded-For)
//	DELIVERY_OSRM_URL         OSRM interno (opcional; sem ele, distâncias estimadas em linha reta)
//	DELIVERY_SOLVER_URL     serviço interno de rotas (opcional; sem ele, usa a heurística própria)
//	DELIVERY_SOLVER_TOKEN     segredo compartilhado com o serviço de rotas (32+ caracteres)
package main

import (
	"context"
	"errors"
	"github.com/delivery/backend/internal/live"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/api"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/httpapi"
	"github.com/delivery/backend/internal/routing"
)

// version: gravada no build da imagem (-ldflags "-X main.version=..."), para saber o que está no ar.
var version = "dev"

func main() {
	// "delivery-api healthcheck": checagem do contêiner (a imagem não tem shell nem curl).
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck(os.Getenv("DELIVERY_ADDR")))
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("version", version)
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
	var originList []string
	for _, o := range strings.Split(os.Getenv("DELIVERY_ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins[o] = true
			originList = append(originList, o)
		}
	}
	// Trava de produção (M6): fora de localhost, configuração insegura não sobe.
	if bad := checkSettings(settings{Addr: addr, DSN: dsn, CookieSecure: os.Getenv("DELIVERY_COOKIE_SECURE") == "1",
		CookieName: os.Getenv("DELIVERY_COOKIE_NAME"), Origins: originList}); len(bad) > 0 {
		for _, b := range bad {
			log.Error("configuração recusada", "motivo", b)
		}
		os.Exit(1)
	}

	var proxy netip.Addr
	if v := os.Getenv("DELIVERY_TRUSTED_PROXY"); v != "" {
		var err error
		if proxy, err = netip.ParseAddr(v); err != nil {
			log.Error("DELIVERY_TRUSTED_PROXY não é um endereço IP")
			os.Exit(1)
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

	planner := routing.NewPlanner()
	if base := os.Getenv("DELIVERY_SOLVER_URL"); base != "" {
		remote, err := routing.NewRemote(base, os.Getenv("DELIVERY_SOLVER_TOKEN"))
		if err != nil {
			log.Error("motor de rotas", "err", err)
			os.Exit(1)
		}
		planner.Solver = routing.BestOf{Primary: remote, Reference: routing.Heuristic{}, Log: log}
	}
	if base := os.Getenv("DELIVERY_OSRM_URL"); base != "" {
		osrm, err := routing.NewOSRM(base)
		if err != nil {
			log.Error("distâncias pelas ruas", "err", err)
			os.Exit(1)
		}
		planner.Matrix = routing.WithReserve{Primary: osrm, Reserve: routing.StraightLine{}, Log: log}
	}

	// Tempo real (§17): uma conexão própria escuta os avisos do banco (LISTEN não cabe no pool).
	hub := live.NewHub(log)
	go hub.Listen(ctx, func(ctx context.Context) (*pgx.Conn, error) { return pgx.Connect(ctx, dsn) })

	h := httpapi.New(httpapi.Config{
		Planner:        planner,
		Auth:           auth.New(pool),
		CookieName:     os.Getenv("DELIVERY_COOKIE_NAME"),
		CookieSecure:   os.Getenv("DELIVERY_COOKIE_SECURE") == "1",
		AllowedOrigins: origins,
		Health:         pool.Ping,
		OpenAPI:        api.OpenAPI,
		Logger:         log,
		Live:           hub,
		TrustedProxy:   proxy,
		// Rastreamento do entregador (D-09): só com DELIVERY_TRACKING_ENABLED=1.
		Tracking: os.Getenv("DELIVERY_TRACKING_ENABLED") == "1",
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
		hub.Close() // conexões WebSocket não entram no Shutdown: encerra-as aqui
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("api ouvindo", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("servidor", "err", err)
		os.Exit(1)
	}
}
