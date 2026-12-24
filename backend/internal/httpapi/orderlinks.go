package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/orderlinks"
	"github.com/delivery/backend/internal/platform/apperr"
)

func (s *server) orderLinkRoutes(mux *http.ServeMux) {
	// Sem Idempotency-Key de propósito: a resposta guardada para o reenvio gravaria o código do link
	// no banco. Repetir só cria outro link; o que ninguém recebeu vence sozinho.
	s.handle(mux, "POST", "/api/v1/orders/{id}/links", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.OrdersCreate), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return orderlinks.Create(ctx, tx, p.UserID, r.PathValue("id"))
		})
	})
	s.handle(mux, "POST", "/api/v1/orders/{id}/links/revoke", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.OrdersCreate), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			n, err := orderlinks.Revoke(ctx, tx, p.UserID, r.PathValue("id"))
			return map[string]int{"revoked": n}, err
		})
	})
	s.handle(mux, "POST", "/api/v1/public/order-status", s.publicOrderStatus)
}

// publicOrderStatus é aberta (sem sessão). O código vem no corpo, não no endereço: endereço vai
// para os registros do servidor e do proxy. Só erro conta no limite, para o cliente que deixa a
// página aberta (ou divide a internet do celular com outros) nunca ficar sem ver o pedido.
func (s *server) publicOrderStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := orderlinks.Lookup(r.Context(), s.cfg.Auth.Pool, in.Code, s.cfg.Tracking)
	if errors.Is(err, apperr.ErrNotFound) {
		if terr := s.cfg.Auth.CountLinkMiss(r.Context(), s.clientIP(r)); terr != nil {
			err = terr
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
