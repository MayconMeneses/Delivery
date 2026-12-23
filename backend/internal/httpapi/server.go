// Package httpapi expõe o domínio por HTTP/JSON (OpenAPI em api/openapi.yaml).
//
// Segurança:
//   - sessão só em cookie HttpOnly + SameSite=Strict (Secure fora do ambiente local);
//   - todo método que altera estado exige o cabeçalho X-CSRF-Protection: 1 (um site
//     de terceiros não consegue enviá-lo sem CORS, que a API não habilita) e, se o
//     navegador enviar Origin, ele precisa estar na lista permitida;
//   - toda rota autenticada passa por auth.InSession, que confere sessão e permissão
//     na mesma transação do comando;
//   - comandos POST exigem Idempotency-Key; o reenvio devolve a mesma resposta.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/delivery/backend/internal/live"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/idempotency"
	"github.com/delivery/backend/internal/lai"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/platform/ids"
	"github.com/delivery/backend/internal/routing"
)

const maxBody = 1 << 20 // 1 MiB

// Config define o comportamento do servidor.
type Config struct {
	Auth           *auth.Service
	CookieName     string          // ex.: "__Host-session" em produção; "session" local
	CookieSecure   bool            // obrigatório fora de localhost
	AllowedOrigins map[string]bool // ex.: {"https://painel.exemplo.com": true}
	Health         func(context.Context) error
	OpenAPI        []byte
	Logger         *slog.Logger
	// Geocoder é o provedor externo de endereços; nil = nenhum configurado (decisão D-03).
	Geocoder lai.Provider
	// Planner calcula rotas; nil = padrão (estimativa em linha reta, sem rede).
	Planner *routing.Planner
	// Live distribui os avisos em tempo real; nil = canal indisponível (503).
	Live *live.Hub
	// LiveRecheck: de quanto em quanto tempo o canal confere a sessão; 0 = 60 s.
	LiveRecheck time.Duration
	// Tracking liga a posição do entregador (D-09). Desligado por padrão: em produção só
	// depois da análise com advogado (LGPD).
	Tracking bool
	// RequestTimeout: prazo de cada requisição (banco travado não pode prender a API); 0 = 15 s.
	// O canal de tempo real tem prazos próprios.
	RequestTimeout time.Duration
	// TrustedProxy é o endereço do proxy HTTPS. Só dele a API aceita X-Forwarded-For; vazio = de ninguém.
	TrustedProxy netip.Addr
}

const defaultRequestTimeout = 15 * time.Second

type server struct{ cfg Config }

// New devolve o handler HTTP completo.
func New(cfg Config) http.Handler {
	if cfg.CookieName == "" {
		cfg.CookieName = "session"
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Planner == nil {
		cfg.Planner = routing.NewPlanner()
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = defaultRequestTimeout
	}
	s := &server{cfg: cfg}
	mux := http.NewServeMux()
	s.routes(mux)
	return s.middleware(mux)
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rid := ids.New()
		h := w.Header()
		h.Set("X-Request-ID", rid)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

		defer func() {
			if rec := recover(); rec != nil {
				s.cfg.Logger.Error("panic", "request_id", rid, "panic", fmt.Sprint(rec))
				problem(sw, http.StatusInternalServerError, "internal", "erro interno")
			}
			s.cfg.Logger.Info("http", "request_id", rid, "method", r.Method, "path", r.URL.Path,
				"status", sw.status, "ms", time.Since(start).Milliseconds())
		}()

		if !safeMethod(r.Method) {
			if r.Header.Get("X-CSRF-Protection") != "1" {
				problem(sw, http.StatusForbidden, "csrf", "cabeçalho X-CSRF-Protection ausente")
				return
			}
			if o := r.Header.Get("Origin"); o != "" && !s.cfg.AllowedOrigins[o] {
				problem(sw, http.StatusForbidden, "csrf", "origem não permitida")
				return
			}
		}
		if hasNUL(r) {
			problem(sw, http.StatusUnprocessableEntity, "invalid", "caractere nulo não é aceito")
			return
		}
		if r.URL.Path != "/api/v1/events" {
			ctx, cancel := context.WithTimeout(r.Context(), s.cfg.RequestTimeout)
			defer cancel()
			r = r.WithContext(ctx)
		}
		next.ServeHTTP(sw, r)
	})
}

// hasNUL: o banco não guarda o caractere nulo em texto; sem esta recusa ele virava erro 500.
func hasNUL(r *http.Request) bool {
	if strings.ContainsRune(r.URL.Path, 0) {
		return true
	}
	for k, vs := range r.URL.Query() {
		if strings.ContainsRune(k, 0) {
			return true
		}
		for _, v := range vs {
			if strings.ContainsRune(v, 0) {
				return true
			}
		}
	}
	return false
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// ---- respostas ---------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// problem segue o formato RFC 9457 (application/problem+json).
func problem(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "about:blank", "title": http.StatusText(status), "status": status, "code": code, "detail": detail,
	})
}

func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var rl *apperr.RateLimitError
	switch {
	case errors.As(err, &rl):
		w.Header().Set("Retry-After", strconv.Itoa(rl.RetryAfterSeconds))
		problem(w, http.StatusTooManyRequests, "rate_limited", "muitas tentativas; aguarde para tentar de novo")
	case errors.Is(err, apperr.ErrUnauthenticated):
		problem(w, http.StatusUnauthorized, "unauthenticated", err.Error())
	case errors.Is(err, apperr.ErrForbidden):
		problem(w, http.StatusForbidden, "forbidden", "acesso negado")
	case errors.Is(err, apperr.ErrNotFound):
		problem(w, http.StatusNotFound, "not_found", "não encontrado")
	case errors.Is(err, apperr.ErrSubscriptionBlocked):
		problem(w, http.StatusPaymentRequired, "subscription_blocked",
			"Assinatura vencida: pedidos novos estão bloqueados até o pagamento ser registrado. O que já está em andamento continua.")
	case errors.Is(err, apperr.ErrIdempotencyMismatch):
		problem(w, http.StatusUnprocessableEntity, "idempotency_mismatch", err.Error())
	case errors.Is(err, apperr.ErrConflict):
		problem(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, apperr.ErrInvalid):
		problem(w, http.StatusUnprocessableEntity, "invalid", err.Error())
	case unavailable(err):
		// Banco travado ou fora do ar: falha passageira, o cliente tenta de novo. Se a conexão caiu
		// durante o commit, pode ter gravado: a Idempotency-Key dos comandos evita repetir.
		s.cfg.Logger.Warn("indisponível", "path", r.URL.Path, "request_id", w.Header().Get("X-Request-ID"), "err", err)
		w.Header().Set("Retry-After", "5")
		problem(w, http.StatusServiceUnavailable, "unavailable", "serviço temporariamente indisponível; tente de novo")
	default:
		s.cfg.Logger.Error("erro interno", "path", r.URL.Path, "request_id", w.Header().Get("X-Request-ID"), "err", err)
		problem(w, http.StatusInternalServerError, "internal", "erro interno")
	}
}

// decode lê um único objeto JSON, recusando campos desconhecidos e corpo grande.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		return apperr.New(apperr.ErrInvalid, "JSON inválido: %v", err)
	}
	// "\u0000" vira o caractere nulo, que o banco recusa em texto (seria erro 500).
	if bytes.Contains(body, []byte(`\u0000`)) {
		return apperr.New(apperr.ErrInvalid, "caractere nulo não é aceito")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return apperr.New(apperr.ErrInvalid, "JSON inválido: %v", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return apperr.New(apperr.ErrInvalid, "o corpo deve conter um único objeto JSON")
	}
	return nil
}

func (s *server) token(r *http.Request) string {
	c, err := r.Cookie(s.cfg.CookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// clientIP é o endereço de quem fez a requisição (limite de tentativas de login). Atrás do proxy, a
// conexão vem sempre dele: vale o último endereço de X-Forwarded-For, o único que o proxy escreveu.
// De qualquer outra origem o cabeçalho é ignorado, porque o próprio cliente pode inventá-lo.
func (s *server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !s.cfg.TrustedProxy.IsValid() || peer.Unmap() != s.cfg.TrustedProxy.Unmap() {
		return host
	}
	xff := r.Header.Values("X-Forwarded-For")
	if len(xff) == 0 {
		return host
	}
	parts := strings.Split(xff[len(xff)-1], ",")
	ip, err := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1]))
	if err != nil {
		return host
	}
	return ip.Unmap().WithZone("").String()
}

type txFn func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error)

// query executa uma leitura autenticada e devolve 200 com o resultado.
func (s *server) query(w http.ResponseWriter, r *http.Request, actions []access.Action, fn txFn) {
	var out any
	err := s.cfg.Auth.InSessionAny(r.Context(), s.token(r), actions, func(ctx context.Context, tx pgx.Tx, p auth.Principal) error {
		var err error
		out, err = fn(ctx, tx, p)
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// command executa um comando autenticado e idempotente. O corpo já decodificado
// (req) entra no hash da chave; a resposta gravada é devolvida nos reenvios.
func (s *server) command(w http.ResponseWriter, r *http.Request, actions []access.Action, op string, req any, status int, fn txFn) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		problem(w, http.StatusBadRequest, "idempotency_key_required", "cabeçalho Idempotency-Key é obrigatório")
		return
	}
	var body []byte
	var replay bool
	err := s.cfg.Auth.InSessionAny(r.Context(), s.token(r), actions, func(ctx context.Context, tx pgx.Tx, p auth.Principal) error {
		var err error
		body, replay, err = idempotency.Run(ctx, tx, p.UserID, key, op, map[string]any{"path": r.URL.Path, "body": req},
			func() (any, error) { return fn(ctx, tx, p) })
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if replay {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func one(a access.Action) []access.Action { return []access.Action{a} }

func trimmed(v string) string { return strings.TrimSpace(v) }

// unavailable: prazo estourado, cliente desistiu, banco recusando conexão ou conexão perdida no
// meio da consulta. Erro de consulta (SQL, permissão, dado) não entra: continua sendo erro interno.
func unavailable(err error) bool {
	var ce *pgconn.ConnectError
	var op *net.OpError
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.As(err, &ce) ||
		errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, pgconn.ErrConnClosed) || errors.As(err, &op) {
		return true
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "57P01", "57P02", "57P03": // desligando, caiu, ainda subindo
			return true
		}
	}
	return false
}
