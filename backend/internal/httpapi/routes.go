package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/addressmetrics"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/billing"
	"github.com/delivery/backend/internal/couriers"
	"github.com/delivery/backend/internal/courierview"
	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/lai"
	"github.com/delivery/backend/internal/observations"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/apperr"
)

// Route descreve uma rota registrada; usada no teste de paridade com o OpenAPI.
type Route struct{ Method, Path string }

// Routes lista as rotas públicas da API, na ordem de registro.
var Routes []Route

func (s *server) handle(mux *http.ServeMux, method, path string, h http.HandlerFunc) {
	Routes = appendUnique(Routes, Route{method, path})
	mux.HandleFunc(method+" "+path, h)
}

func appendUnique(rs []Route, r Route) []Route {
	for _, x := range rs {
		if x == r {
			return rs
		}
	}
	return append(rs, r)
}

type versioned struct {
	ExpectedVersion int32 `json:"expected_version"`
}

// courierStep: passo do entregador; device_at é a hora registrada no aparelho (fila offline).
type courierStep struct {
	versioned
	DeviceAt *time.Time `json:"device_at,omitempty"`
}

func (s *server) routes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/healthz", s.health)
	s.handle(mux, "GET", "/api/v1/events", s.events)
	s.handle(mux, "GET", "/api/v1/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		_, _ = w.Write(s.cfg.OpenAPI)
	})

	// Autenticação e sessões.
	s.handle(mux, "POST", "/api/v1/auth/login", s.login)
	s.handle(mux, "POST", "/api/v1/auth/logout", s.logout)
	s.handle(mux, "POST", "/api/v1/auth/password", s.changePassword)
	s.handle(mux, "GET", "/api/v1/subscription", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.OrdersRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return billing.State(ctx, tx)
		})
	})
	s.handle(mux, "GET", "/api/v1/me", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.SessionsSelf), func(_ context.Context, _ pgx.Tx, p auth.Principal) (any, error) {
			perms := []access.Action{}
			for _, a := range access.AllActions {
				if access.Can(p.Role, a) {
					perms = append(perms, a)
				}
			}
			return map[string]any{"user_id": p.UserID, "tenant_id": p.TenantID, "role": p.Role,
				"session_id": p.SessionID, "permissions": perms}, nil
		})
	})
	s.handle(mux, "POST", "/api/v1/sessions/{id}/revoke", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Reason string `json:"reason"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.query(w, r, one(access.SessionsSelf), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return map[string]bool{"revoked": true}, auth.RevokeSession(ctx, tx, p, r.PathValue("id"), in.Reason)
		})
	})
	s.handle(mux, "POST", "/api/v1/users/{id}/sessions/revoke", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Reason string `json:"reason"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.query(w, r, one(access.SessionsRevokeAny), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			n, err := auth.RevokeUserSessions(ctx, tx, p, r.PathValue("id"), in.Reason)
			return map[string]int64{"revoked": n}, err
		})
	})

	s.teamRoutes(mux)
	s.customerRoutes(mux)
	s.orderRoutes(mux)
	s.orderLinkRoutes(mux)
	s.deliveryFeeRoutes(mux)
	s.courierRoutes(mux)
	s.deliveryRoutes(mux)
	s.routingRoutes(mux)
	s.financeRoutes(mux)
	s.cashRoutes(mux)
	s.payRoutes(mux)
	s.trackingRoutes(mux)
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Health != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.cfg.Health(ctx); err != nil {
			problem(w, http.StatusServiceUnavailable, "unavailable", "banco indisponível")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		TenantID string `json:"tenant_id"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	res, err := s.cfg.Auth.Login(r.Context(), auth.LoginInput{
		Email: in.Email, Password: in.Password, TenantID: in.TenantID, IP: s.clientIP(r), UserAgent: r.UserAgent(),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setSession(w, res)
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": res.Principal.UserID, "tenant_id": res.Principal.TenantID,
		"role": res.Principal.Role, "expires_at": res.ExpiresAt,
	})
}

func (s *server) setSession(w http.ResponseWriter, res auth.LoginResult) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cfg.CookieName, Value: res.Token, Path: "/", Expires: res.ExpiresAt,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
}

// changePassword troca a senha do próprio usuário e renova o cookie da sessão atual.
func (s *server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	res, err := s.cfg.Auth.ChangePassword(r.Context(), s.token(r), in.Current, in.New)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setSession(w, res)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	err := s.cfg.Auth.Logout(r.Context(), s.token(r))
	http.SetCookie(w, &http.Cookie{
		Name: s.cfg.CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) customerRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/customers", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.CustomersRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return customers.Search(ctx, tx, trimmed(r.URL.Query().Get("q")), 20)
		})
	})
	s.handle(mux, "GET", "/api/v1/customers/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.CustomersRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return customers.Get(ctx, tx, r.PathValue("id"))
		})
	})
	s.handle(mux, "POST", "/api/v1/customers", func(w http.ResponseWriter, r *http.Request) {
		var in customers.CreateInput
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.CustomersWrite), "customer.create", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return customers.Create(ctx, tx, p.UserID, in)
			})
	})
	s.handle(mux, "PUT", "/api/v1/customers/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			customers.CreateInput
			ExpectedVersion int32 `json:"expected_version"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.query(w, r, one(access.CustomersWrite), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return customers.Update(ctx, tx, p.UserID, r.PathValue("id"), in.ExpectedVersion, in.CreateInput)
		})
	})
	s.handle(mux, "POST", "/api/v1/addresses/{id}/archive", func(w http.ResponseWriter, r *http.Request) {
		var in versioned
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.CustomersWrite), "address.archive", in, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return customers.ArchiveAddress(ctx, tx, p.UserID, r.PathValue("id"), in.ExpectedVersion)
			})
	})
	s.handle(mux, "POST", "/api/v1/deliveries/{id}/location", func(w http.ResponseWriter, r *http.Request) {
		var in observations.Input
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.DeliveriesCourierOps), "delivery.location", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return observations.Record(ctx, tx, p.UserID, r.PathValue("id"), in)
			})
	})
	s.handle(mux, "GET", "/api/v1/address-observations", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.AddressesReviewLocation), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return observations.ListPending(ctx, tx, 50)
		})
	})
	s.handle(mux, "GET", "/api/v1/address-metrics", func(w http.ResponseWriter, r *http.Request) {
		raw, given := r.URL.Query().Get("days"), r.URL.Query().Has("days")
		n, convErr := strconv.Atoi(raw)
		if given && convErr != nil {
			n = 0
		}
		days, err := addressmetrics.ParseDays(n, given)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.query(w, r, one(access.AddressesReviewLocation), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return addressmetrics.Build(ctx, tx, days)
		})
	})
	s.handle(mux, "POST", "/api/v1/address-observations/{id}/review", func(w http.ResponseWriter, r *http.Request) {
		var in observations.ReviewInput
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.AddressesReviewLocation), "address_observation.review", in, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return observations.Review(ctx, tx, p.UserID, r.PathValue("id"), in)
			})
	})
	s.handle(mux, "GET", "/api/v1/lai/search", func(w http.ResponseWriter, r *http.Request) {
		// Sessão antes de validar a busca: sem login a resposta é sempre 401.
		var q lai.Query
		var internal []lai.Suggestion
		err := s.cfg.Auth.InSessionAny(r.Context(), s.token(r), one(access.CustomersRead),
			func(ctx context.Context, tx pgx.Tx, _ auth.Principal) error {
				var e error
				if q, e = lai.ParseQuery(r.URL.Query().Get("q"), r.URL.Query().Get("city_id")); e != nil {
					return e
				}
				internal, e = lai.Search(ctx, tx, q)
				return e
			})
		if err != nil {
			s.fail(w, r, err)
			return
		}
		// Provedor externo só depois de fechar a transação: nada de segurar conexão esperando rede.
		writeJSON(w, http.StatusOK, lai.Complete(r.Context(), s.cfg.Geocoder, q, internal))
	})
	s.handle(mux, "POST", "/api/v1/lai/corrections", func(w http.ResponseWriter, r *http.Request) {
		var in lai.CorrectionInput
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.CustomersWrite), "lai.correction", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return lai.AddCorrection(ctx, tx, p.UserID, in)
			})
	})
	s.handle(mux, "GET", "/api/v1/customers/{id}/addresses", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.CustomersRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			if _, err := customers.Get(ctx, tx, r.PathValue("id")); err != nil {
				return nil, err
			}
			return customers.ListAddresses(ctx, tx, r.PathValue("id"))
		})
	})
	s.handle(mux, "POST", "/api/v1/customers/{id}/addresses", func(w http.ResponseWriter, r *http.Request) {
		var in customers.AddressInput
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.CustomersWrite), "address.create", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return customers.AddAddress(ctx, tx, p.UserID, r.PathValue("id"), in)
			})
	})
	s.handle(mux, "PUT", "/api/v1/addresses/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			customers.AddressInput
			ExpectedVersion int32 `json:"expected_version"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.query(w, r, one(access.CustomersWrite), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return customers.UpdateAddress(ctx, tx, p.UserID, r.PathValue("id"), in.ExpectedVersion, in.AddressInput)
		})
	})
}

func (s *server) orderRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/orders", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.OrdersRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return orders.ListActive(ctx, tx, 200)
		})
	})
	s.handle(mux, "GET", "/api/v1/order-history", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.OrdersRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			v := r.URL.Query()
			q, err := orders.ParseHistory(v.Get("from"), v.Get("to"), v.Get("q"), v.Get("page"))
			if err != nil {
				return nil, err
			}
			return orders.History(ctx, tx, q)
		})
	})
	s.handle(mux, "GET", "/api/v1/orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.OrdersRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return orders.Get(ctx, tx, r.PathValue("id"))
		})
	})
	s.handle(mux, "POST", "/api/v1/orders", func(w http.ResponseWriter, r *http.Request) {
		var in orders.CreateInput
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.OrdersCreate), "order.create", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return orders.Create(ctx, tx, p.UserID, in)
			})
	})
	s.handle(mux, "POST", "/api/v1/orders/{id}/advance", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			versioned
			To string `json:"to"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.OrdersAdvance), "order.advance", in, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return orders.Advance(ctx, tx, p.UserID, r.PathValue("id"), in.To, in.ExpectedVersion)
			})
	})
	s.handle(mux, "POST", "/api/v1/orders/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			versioned
			Reason string `json:"reason"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.OrdersCancel), "order.cancel", in, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return orders.Cancel(ctx, tx, p.UserID, r.PathValue("id"), in.Reason, in.ExpectedVersion)
			})
	})
}

func (s *server) courierRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/couriers", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.CouriersRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return couriers.List(ctx, tx)
		})
	})
	s.handle(mux, "POST", "/api/v1/couriers", func(w http.ResponseWriter, r *http.Request) {
		var in couriers.CreateInput
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.CouriersManage), "courier.create", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return couriers.Create(ctx, tx, p.UserID, in)
			})
	})
	s.handle(mux, "POST", "/api/v1/couriers/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Status string `json:"status"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, []access.Action{access.CouriersManage, access.CouriersOwnStatus}, "courier.status", in, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				id := r.PathValue("id")
				if !access.Can(p.Role, access.CouriersManage) {
					c, err := couriers.Get(ctx, tx, id)
					if err != nil {
						return nil, err
					}
					if c.UserID != p.UserID {
						return nil, apperr.New(apperr.ErrForbidden, "o entregador só altera a própria situação")
					}
					if in.Status != "available" && in.Status != "offline" {
						return nil, apperr.New(apperr.ErrForbidden, "o entregador só fica disponível ou offline")
					}
				}
				return couriers.SetStatus(ctx, tx, p.UserID, id, in.Status)
			})
	})
}

func (s *server) deliveryRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/courier/tasks", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.DeliveriesCourierOps), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return courierview.Tasks(ctx, tx, p.UserID)
		})
	})
	s.handle(mux, "GET", "/api/v1/courier/me", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.CouriersOwnStatus), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return couriers.GetByUser(ctx, tx, p.UserID)
		})
	})
	s.handle(mux, "GET", "/api/v1/deliveries/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, []access.Action{access.DeliveriesRead, access.DeliveriesCourierOps},
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				d, err := deliveries.Get(ctx, tx, r.PathValue("id"))
				if err != nil || access.Can(p.Role, access.DeliveriesRead) {
					return d, err
				}
				// Entregador: só a entrega atribuída a ele; as outras parecem inexistentes.
				c, err := couriers.GetByUser(ctx, tx, p.UserID)
				if err != nil || d.CourierID != c.ID {
					return nil, apperr.New(apperr.ErrNotFound, "entrega")
				}
				return d, nil
			})
	})
	s.handle(mux, "POST", "/api/v1/deliveries/{id}/assign", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			versioned
			CourierID string `json:"courier_id"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.DeliveriesAssign), "delivery.assign", in, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return deliveries.Assign(ctx, tx, p.UserID, r.PathValue("id"), in.CourierID, in.ExpectedVersion)
			})
	})
	type step func(ctx context.Context, tx pgx.Tx, actor, id string, v int32) (deliveries.Delivery, error)
	for name, fn := range map[string]step{
		"pickup": deliveries.PickUp, "depart": deliveries.Depart,
	} {
		s.handle(mux, "POST", "/api/v1/deliveries/{id}/"+name, func(w http.ResponseWriter, r *http.Request) {
			var in courierStep
			if err := decode(w, r, &in); err != nil {
				s.fail(w, r, err)
				return
			}
			s.command(w, r, one(access.DeliveriesCourierOps), "delivery."+name, in, http.StatusOK,
				func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
					return fn(deliveries.WithDeviceTime(ctx, in.DeviceAt), tx, p.UserID, r.PathValue("id"), in.ExpectedVersion)
				})
		})
	}
	s.handle(mux, "POST", "/api/v1/deliveries/{id}/complete", s.completeDelivery)
	s.handle(mux, "POST", "/api/v1/deliveries/{id}/fail", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			courierStep
			Reason string `json:"reason"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.DeliveriesCourierOps), "delivery.fail", in, http.StatusOK,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return deliveries.Fail(deliveries.WithDeviceTime(ctx, in.DeviceAt), tx, p.UserID, r.PathValue("id"), in.ExpectedVersion, in.Reason)
			})
	})
}
