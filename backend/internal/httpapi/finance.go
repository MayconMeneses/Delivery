package httpapi

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/finance"
	"github.com/delivery/backend/internal/platform/apperr"
)

// completeStep: conclusão da entrega, com o que o entregador recebeu (opcional: aparelhos
// antigos e pedidos já pagos concluem sem ele). Só a conclusão aceita recebimento.
type completeStep struct {
	courierStep
	Payment *finance.Payment `json:"payment,omitempty"`
}

func (s *server) completeDelivery(w http.ResponseWriter, r *http.Request) {
	var in completeStep
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	s.command(w, r, one(access.DeliveriesCourierOps), "delivery.complete", in, http.StatusOK,
		func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			if in.Payment != nil {
				if err := in.Payment.Validate(); err != nil {
					return nil, err
				}
			}
			d, err := deliveries.Complete(deliveries.WithDeviceTime(ctx, in.DeviceAt), tx, p.UserID, r.PathValue("id"), in.ExpectedVersion)
			if err != nil || in.Payment == nil {
				return d, err
			}
			// Entrega e entregador vêm da entrega concluída, não do corpo da requisição.
			_, err = finance.RecordOnDelivery(ctx, tx, p.UserID, d.OrderID, d.ID, d.CourierID, *in.Payment, in.DeviceAt)
			return d, err
		})
}

func (s *server) financeRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/orders/{id}/payments", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.FinanceRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			id := r.PathValue("id")
			if err := orderExists(ctx, tx, id); err != nil {
				return nil, err
			}
			es, err := finance.ListForOrder(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			var received int64
			for _, e := range es {
				received += e.AmountCents
			}
			return map[string]any{"entries": es, "received_cents": received}, nil
		})
	})
	s.handle(mux, "POST", "/api/v1/orders/{id}/payments", func(w http.ResponseWriter, r *http.Request) {
		var in finance.Payment
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.FinanceManage), "payment.record", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return finance.RecordByStaff(ctx, tx, p.UserID, r.PathValue("id"), in)
			})
	})
	s.handle(mux, "POST", "/api/v1/payments/{id}/reverse", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Reason string `json:"reason"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.FinanceManage), "payment.reverse", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return finance.Reverse(ctx, tx, p.UserID, r.PathValue("id"), in.Reason)
			})
	})
}

func (s *server) cashRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/finance/cash", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.FinanceRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return finance.CashAll(ctx, tx)
		})
	})
	s.handle(mux, "GET", "/api/v1/couriers/{id}/cash", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.FinanceRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			c, err := finance.Cash(ctx, tx, r.PathValue("id"))
			if err != nil {
				return nil, err
			}
			hs, err := finance.Handovers(ctx, tx, c.CourierID)
			return map[string]any{"cash": c, "handovers": hs}, err
		})
	})
	s.handle(mux, "POST", "/api/v1/couriers/{id}/cash-handovers", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			AmountCents int64  `json:"amount_cents"`
			Note        string `json:"note"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.FinanceManage), "cash.handover", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return finance.RecordHandover(ctx, tx, p.UserID, r.PathValue("id"), in.AmountCents, in.Note)
			})
	})
	s.handle(mux, "GET", "/api/v1/finance/daily", func(w http.ResponseWriter, r *http.Request) {
		date, err := finance.ParseDate(r.URL.Query().Get("date"))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.query(w, r, one(access.FinanceRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return finance.DailyReport(ctx, tx, date)
		})
	})
	// Entregador: só o próprio caixa (o usuário logado define qual).
	s.handle(mux, "GET", "/api/v1/courier/cash", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.DeliveriesCourierOps), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			return finance.CashForUser(ctx, tx, p.UserID)
		})
	})
}

func (s *server) payRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET", "/api/v1/finance/courier-pay", func(w http.ResponseWriter, r *http.Request) {
		from, to, err := finance.ParseRange(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.query(w, r, one(access.FinanceRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return finance.Pay(ctx, tx, from, to, nil)
		})
	})
	s.handle(mux, "GET", "/api/v1/finance/courier-pay/rules", func(w http.ResponseWriter, r *http.Request) {
		s.query(w, r, one(access.FinanceRead), func(ctx context.Context, tx pgx.Tx, _ auth.Principal) (any, error) {
			return finance.Rules(ctx, tx)
		})
	})
	s.handle(mux, "POST", "/api/v1/finance/courier-pay/rules", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Kind             string `json:"kind"`
			PerDeliveryCents int64  `json:"per_delivery_cents"`
			DailyCents       int64  `json:"daily_cents"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.FinanceManage), "courier_pay.rule_set", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return finance.SetRule(ctx, tx, p.UserID, in.Kind, in.PerDeliveryCents, in.DailyCents)
			})
	})
	s.handle(mux, "POST", "/api/v1/deliveries/{id}/trip-pay", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			AmountCents int64  `json:"amount_cents"`
			Reason      string `json:"reason"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.FinanceManage), "courier_pay.trip_pay", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return finance.PayTrip(ctx, tx, p.UserID, r.PathValue("id"), in.AmountCents, in.Reason)
			})
	})
	s.handle(mux, "POST", "/api/v1/courier-pay-adjustments/{id}/reverse", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Reason string `json:"reason"`
		}
		if err := decode(w, r, &in); err != nil {
			s.fail(w, r, err)
			return
		}
		s.command(w, r, one(access.FinanceManage), "courier_pay.trip_reverse", in, http.StatusCreated,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
				return finance.ReverseAdjustment(ctx, tx, p.UserID, r.PathValue("id"), in.Reason)
			})
	})
	// Entregador: só o próprio pagamento (o usuário logado define qual).
	s.handle(mux, "GET", "/api/v1/courier/pay", func(w http.ResponseWriter, r *http.Request) {
		from, to, err := finance.ParseRange(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.query(w, r, one(access.DeliveriesCourierOps), func(ctx context.Context, tx pgx.Tx, p auth.Principal) (any, error) {
			id, err := finance.CourierIDForUser(ctx, tx, p.UserID)
			if err != nil {
				return nil, err
			}
			return finance.Pay(ctx, tx, from, to, &id)
		})
	})
}

func orderExists(ctx context.Context, tx pgx.Tx, id string) error {
	var x string
	return apperr.FromDB(tx.QueryRow(ctx, `SELECT id::text FROM app.orders WHERE id = $1`, id).Scan(&x))
}
