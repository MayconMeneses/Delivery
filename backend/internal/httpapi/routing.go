package httpapi

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/routing"
)

func (s *server) routingRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/establishment/location", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.RoutesPlan), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			o, err := routing.GetOrigin(ctx, tx)
			return map[string]any{"location": o}, err
		})
	})
	s.handle(mux, "PUT", "/api/v1/establishment/location", func(w http.ResponseWriter, r *http.Request) {
		var in routing.OriginInput
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.query(w, r, one(access.TenantAdmin), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			o, err := routing.SetOrigin(ctx, tx, p.UserID, in)
			return map[string]any{"location": o}, err
		})
	})
	s.handle(mux, "POST", "/api/v1/route-plans", s.createPlan)
	s.handle(mux, "GET", "/api/v1/route-plans/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.RoutesPlan), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return routing.GetPlan(ctx, tx, r.PathValue("id"))
		})
	})
	s.handle(mux, "POST", "/api/v1/route-plans/{id}/apply", func(w http.ResponseWriter, r *http.Request) {
		s.command(w, r, one(access.RoutesApply), "route_plan.apply", nil, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return routing.Apply(ctx, tx, p.UserID, r.PathValue("id"))
			})
	})
	s.handle(mux, "GET", "/api/v1/routes/active", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.RoutesPlan), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return routing.ActiveRoutes(ctx, tx)
		})
	})
	// Entregador: a rota mudou e ele ainda não confirmou que viu.
	s.handle(mux, "GET", "/api/v1/courier/route-notice", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.DeliveriesCourierOps), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			n, err := routing.PendingNotice(ctx, tx, p.UserID)
			return map[string]any{"pending": n}, err
		})
	})
	s.handle(mux, "POST", "/api/v1/courier/routes/{id}/acknowledge", func(w http.ResponseWriter, r *http.Request) {
		s.command(w, r, one(access.DeliveriesCourierOps), "route.acknowledge", nil, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return routing.Acknowledge(ctx, tx, p.UserID, r.PathValue("id"))
			})
	})
}

// createPlan: retrato numa transação curta, cálculo fora de transação e gravação no comando
// idempotente. No reenvio o cálculo repetido é descartado e volta a resposta original.
func (s *server) createPlan(w http.ResponseWriter, r *http.Request) {
	var in routing.PlanInput
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if r.Header.Get("Idempotency-Key") == "" {
		problem(w, http.StatusBadRequest, "idempotency_key_required", "cabeçalho Idempotency-Key é obrigatório")
		return
	}
	var prob *routing.Problem
	var tenant string
	err := s.cfg.Auth.InSessionAny(r.Context(), s.token(r), one(access.RoutesPlan),
		func(ctx context.Context, tx pgx.Tx, p auth.Principal) error {
			var err error
			tenant = p.TenantID
			prob, err = routing.Snapshot(ctx, tx, in)
			return err
		})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	sol, err := s.cfg.Planner.Run(r.Context(), tenant, prob)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.command(w, r, one(access.RoutesPlan), "route_plan.create", in, http.StatusCreated,
		func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return routing.Store(ctx, tx, p.UserID, in.NormalReason(), *prob, sol)
		})
}
