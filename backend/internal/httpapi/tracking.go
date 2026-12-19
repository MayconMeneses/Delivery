package httpapi

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/finance"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/tracking"
)

// write executa uma escrita autenticada SEM chave de idempotência. Só para o que repetir não
// faz mal (posição: um ponto a mais no trajeto, e o servidor ignora rajadas).
func (s *server) write(w http.ResponseWriter, r *http.Request, actions []access.Action, status int, fn txFn) {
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
	writeJSON(w, status, out)
}

var errTrackingOff = apperr.New(apperr.ErrNotFound, "rastreamento desligado neste servidor")

// trackingRoutes: posição do entregador (D-09). Desligado por padrão (Config.Tracking).
func (s *server) trackingRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/courier/tracking", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.DeliveriesCourierOps), func(context.Context, pgx.Tx, auth.Principal) (any, error) {
			return map[string]any{"enabled": s.cfg.Tracking, "send_every_seconds": tracking.SendEverySeconds,
				"send_every_meters": tracking.SendEveryMeters, "retention_days": tracking.RetentionDays}, nil
		})
	})
	s.handle(mux, "POST", "/api/v1/courier/positions", func(w http.ResponseWriter, r *http.Request) {
		if !s.cfg.Tracking {
			s.fail(w, r, errTrackingOff)
			return
		}
		var in tracking.Input
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.write(w, r, one(access.DeliveriesCourierOps), http.StatusCreated, func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return tracking.Record(ctx, tx, p.UserID, in)
		})
	})
	// O entregador vê o próprio trajeto mesmo com o rastreamento desligado (direito de acesso).
	s.handle(mux, "GET", "/api/v1/courier/positions", func(w http.ResponseWriter, r *http.Request) {
		date, err := finance.ParseDate(r.URL.Query().Get("date"))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.query(w, r, one(access.DeliveriesCourierOps), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return tracking.Mine(ctx, tx, p.UserID, date)
		})
	})
	s.handle(mux, "GET", "/api/v1/couriers/live", func(w http.ResponseWriter, r *http.Request) {
		if !s.cfg.Tracking {
			s.fail(w, r, errTrackingOff)
			return
		}
		s.query(w, r, one(access.LocationRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return tracking.LiveAll(ctx, tx)
		})
	})
}
