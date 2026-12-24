package httpapi

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/deliveryfees"
)

// Tabela de taxas por bairro (D-13): proprietário e gerente mudam; quem vê pedidos consulta.
func (s *server) deliveryFeeRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/delivery-fees", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.OrdersRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return deliveryfees.List(ctx, tx)
		})
	})
	s.handle(mux, "GET", "/api/v1/addresses/{id}/delivery-fee", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.OrdersCreate), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			f, err := deliveryfees.ForAddress(ctx, tx, r.PathValue("id"))
			return map[string]any{"suggestion": f}, err
		})
	})
	s.handle(mux, "POST", "/api/v1/delivery-fees", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Place    string `json:"place"`
			City     string `json:"city"`
			FeeCents int64  `json:"fee_cents"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.FinanceManage), "delivery_fee.create", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return deliveryfees.Create(ctx, tx, p.UserID, in.Place, in.City, in.FeeCents)
			})
	})
	s.handle(mux, "PUT", "/api/v1/delivery-fees/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			FeeCents        int64 `json:"fee_cents"`
			ExpectedVersion int32 `json:"expected_version"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.FinanceManage), "delivery_fee.set", in, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return deliveryfees.SetFee(ctx, tx, p.UserID, r.PathValue("id"), in.FeeCents, in.ExpectedVersion)
			})
	})
	s.handle(mux, "POST", "/api/v1/delivery-fees/{id}/remove", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ExpectedVersion int32 `json:"expected_version"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.FinanceManage), "delivery_fee.remove", in, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return deliveryfees.Remove(ctx, tx, p.UserID, r.PathValue("id"), in.ExpectedVersion)
			})
	})
}
