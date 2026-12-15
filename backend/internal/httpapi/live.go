package httpapi

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/net/websocket"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/live"
	"github.com/delivery/backend/internal/platform/apperr"
)

const (
	liveHeartbeat    = 25 * time.Second
	liveWriteTimeout = 10 * time.Second
	liveMaxMessage   = 1024
	defaultRecheck   = 60 * time.Second
)

// Quem pode abrir o canal: equipe que vê pedidos ou entregador com entregas.
var liveActions = []access.Action{access.OrdersRead, access.DeliveriesCourierOps}

// liveWho resolve, dentro da sessão, a quem o canal pertence. O estabelecimento vem da sessão.
func liveWho(ctx context.Context, tx pgx.Tx, p auth.Principal) (courierID string, err error) {
	if p.Role != "courier" {
		return "", nil
	}
	err = tx.QueryRow(ctx, `SELECT id::text FROM app.couriers WHERE user_id = $1`, p.UserID).Scan(&courierID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", apperr.New(apperr.ErrForbidden, "usuário entregador sem cadastro de entregador")
	}
	return courierID, err
}

// events abre o canal de avisos em tempo real (WebSocket).
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Live == nil {
		problem(w, http.StatusServiceUnavailable, "unavailable", "tempo real indisponível")
		return
	}
	// O navegador manda o cookie em qualquer conexão WebSocket, até de outro site: a origem decide.
	if o := r.Header.Get("Origin"); o == "" || !s.cfg.AllowedOrigins[o] {
		problem(w, http.StatusForbidden, "csrf", "origem não permitida")
		return
	}
	token := s.token(r)
	var p auth.Principal
	var courierID string
	err := s.cfg.Auth.InSessionAny(r.Context(), token, liveActions, func(ctx context.Context, tx pgx.Tx, pr auth.Principal) error {
		p = pr
		var err error
		courierID, err = liveWho(ctx, tx, pr)
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	sub, err := s.cfg.Live.Subscribe(p.TenantID, p.UserID, courierID)
	if err != nil {
		problem(w, http.StatusTooManyRequests, "too_many", err.Error())
		return
	}
	defer s.cfg.Live.Unsubscribe(sub)

	recheck := s.cfg.LiveRecheck
	if recheck <= 0 {
		recheck = defaultRecheck
	}
	ws := websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil }, // origem já conferida acima
		Handler: func(c *websocket.Conn) {
			s.serveLive(c, sub, token, p, courierID, recheck)
		},
	}
	ws.ServeHTTP(w, r)
}

func (s *server) serveLive(c *websocket.Conn, sub *live.Sub, token string, p auth.Principal, courierID string, recheck time.Duration) {
	defer c.Close()
	// Os prazos do http.Server continuam valendo depois do upgrade; o canal define os seus.
	_ = c.SetDeadline(time.Time{})
	c.MaxPayloadBytes = liveMaxMessage
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// O cliente não manda nada útil; ler serve para notar o fechamento (e recusar mensagens grandes).
	go func() {
		defer cancel()
		var msg string
		for websocket.Message.Receive(c, &msg) == nil {
		}
	}()

	send := func(v live.Wire) bool {
		_ = c.SetWriteDeadline(time.Now().Add(liveWriteTimeout))
		return websocket.JSON.Send(c, v) == nil
	}
	if !send(live.Resync) {
		return
	}
	beat := time.NewTicker(liveHeartbeat)
	defer beat.Stop()
	check := time.NewTicker(recheck)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case v, ok := <-sub.C:
			if !ok || !send(v) {
				return // descartado por lentidão ou servidor encerrando: o cliente reconecta e ressincroniza
			}
		case <-beat.C:
			if !send(live.Ping) {
				return
			}
		case <-check.C:
			// Sessão revogada, vencida ou com outro papel: fecha o canal.
			err := s.cfg.Auth.InSessionAny(ctx, token, liveActions, func(ctx context.Context, tx pgx.Tx, pr auth.Principal) error {
				if pr.TenantID != p.TenantID || pr.Role != p.Role {
					return apperr.New(apperr.ErrForbidden, "sessão mudou")
				}
				now, err := liveWho(ctx, tx, pr)
				if err == nil && now != courierID {
					err = apperr.New(apperr.ErrForbidden, "sessão mudou")
				}
				return err
			})
			if err != nil {
				return
			}
		}
	}
}

// Hijack e Unwrap: o upgrade para WebSocket precisa do ResponseWriter original.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("conexão não permite upgrade")
	}
	w.status = http.StatusSwitchingProtocols
	return h.Hijack()
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
