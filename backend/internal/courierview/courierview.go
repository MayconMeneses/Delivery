// Package courierview monta a visão mínima que o entregador precisa para trabalhar:
// as próprias entregas, o endereço copiado no pedido, o valor a cobrar e o contato.
// Nada além disso (minimização de dados).
package courierview

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/orders"
)

type Task struct {
	Delivery      deliveries.Delivery    `json:"delivery"`
	OrderStatus   string                 `json:"order_status"`
	Address       orders.AddressSnapshot `json:"address"`
	TotalCents    int64                  `json:"total_cents"`
	PaymentMethod string                 `json:"payment_method"`
	PaymentStatus string                 `json:"payment_status"`
	CustomerName  string                 `json:"customer_name"`
	CustomerPhone string                 `json:"customer_phone"`
}

// Tasks devolve as entregas em andamento do entregador vinculado ao usuário.
func Tasks(ctx context.Context, tx pgx.Tx, userID string) ([]Task, error) {
	ds, err := deliveries.ListForCourierUser(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0, len(ds))
	for _, d := range ds {
		o, err := orders.Get(ctx, tx, d.OrderID)
		if err != nil {
			return nil, err
		}
		c, err := customers.Get(ctx, tx, o.CustomerID)
		if err != nil {
			return nil, err
		}
		out = append(out, Task{
			Delivery: d, OrderStatus: o.Status, Address: o.Address, TotalCents: o.TotalCents,
			PaymentMethod: o.PaymentMethod, PaymentStatus: o.PaymentStatus,
			CustomerName: c.Name, CustomerPhone: c.Phone,
		})
	}
	return out, nil
}
