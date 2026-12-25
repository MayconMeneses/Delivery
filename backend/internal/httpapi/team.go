package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/team"
)

// Equipe (D-14): cadastro, contato, perfil, desativação e link de acesso.
func (s *server) teamRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/team", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.UsersManage), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return team.List(ctx, tx, p)
		})
	})
	s.handle(mux, "POST", "/api/v1/team", func(w http.ResponseWriter, r *http.Request) {
		var in team.Input
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.UsersManage), "team.create", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return team.Create(ctx, tx, p, in)
			})
	})
	s.handle(mux, "PUT", "/api/v1/team/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name  string `json:"name"`
			Role  string `json:"role"`
			Email string `json:"email"`
			Phone string `json:"phone"`
			versioned
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.UsersManage), "team.update", in, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return team.Update(ctx, tx, p, r.PathValue("id"),
					team.Input{Name: in.Name, Role: in.Role, Email: in.Email, Phone: in.Phone}, in.ExpectedVersion)
			})
	})
	for action, fn := range map[string]func(context.Context, pgx.Tx, auth.Principal, string, int32) (team.Member, error){
		"deactivate": team.Deactivate, "reactivate": team.Reactivate,
	} {
		s.handle(mux, "POST", "/api/v1/team/{id}/"+action, func(w http.ResponseWriter, r *http.Request) {
			var in versioned
			if err := decode(w, r, &in); err != nil {
				s.fail(w, r, err)
				return
			}
			s.command(w, r, one(access.UsersManage), "team."+action, in, http.StatusOK,
				func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
					return fn(ctx, tx, p, r.PathValue("id"), in.ExpectedVersion)
				})
		})
	}
	// Sem Idempotency-Key de propósito: a resposta guardada para o reenvio gravaria o código do link
	// no banco. Repetir cancela o link anterior e cria outro.
	s.handle(mux, "POST", "/api/v1/team/{id}/access-link", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.UsersManage), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return auth.CreateAccessLink(ctx, tx, p, r.PathValue("id"))
		})
	})

	// Abertas (sem sessão): só com o código, que vem no corpo e não no endereço.
	s.handle(mux, "POST", "/api/v1/public/access-link", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Code string `json:"code"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		v, err := s.cfg.Auth.LookupAccessLink(r.Context(), in.Code)
		if err != nil {
			s.failLink(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	})
	s.handle(mux, "POST", "/api/v1/public/access-link/password", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Code     string `json:"code"`
			Password string `json:"password"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		if err := s.cfg.Auth.UseAccessLink(r.Context(), in.Code, in.Password); err != nil {
			s.failLink(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// failLink conta no limite por endereço só o link que não abre.
func (s *server) failLink(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, apperr.ErrNotFound) {
		if terr := s.cfg.Auth.CountLinkMiss(r.Context(), s.clientIP(r)); terr != nil {
			err = terr
		}
	}
	s.fail(w, r, err)
}
