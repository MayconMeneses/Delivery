// Package courierview monta a visão mínima que o entregador precisa para trabalhar:
// as próprias entregas, o endereço copiado no pedido, o valor a cobrar e o contato.
// Nada além disso (minimização de dados).
package courierview

import (
	"context"
	"sort"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/finance"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/routing"
)

// Item: o que conferir na sacola. Sem o preço de cada um; o valor a cobrar já vai no total.
type Item struct {
	Description string `json:"description"`
	Quantity    int32  `json:"quantity"`
}

type Task struct {
	Delivery      deliveries.Delivery    `json:"delivery"`
	OrderStatus   string                 `json:"order_status"`
	Address       orders.AddressSnapshot `json:"address"`
	TotalCents    int64                  `json:"total_cents"`
	PaymentMethod string                 `json:"payment_method"`
	PaymentStatus string                 `json:"payment_status"`
	// ReceivedCents: o que já foi registrado como recebido (ex.: Pix confirmado pela loja).
	ReceivedCents int64  `json:"received_cents"`
	CustomerName  string `json:"customer_name"`
	CustomerPhone string `json:"customer_phone"`
	Items         []Item `json:"items"`
	Notes         string `json:"notes"`
	// StopPosition é a ordem na rota vigente; nil = fora de rota planejada.
	StopPosition *int `json:"stop_position"`
}

// Tasks devolve as entregas em andamento do entregador vinculado ao usuário.
func Tasks(ctx context.Context, tx pgx.Tx, userID string) ([]Task, error) {
	ds, err := deliveries.ListForCourierUser(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	positions, err := routing.StopPositions(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ds))
	for i, d := range ds {
		ids[i] = d.OrderID
	}
	contents, err := orders.ListContents(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0, len(ds))
	for _, d := range ds {
		o, err := orders.Get(ctx, tx, d.OrderID)
		if err != nil {
			return nil, err
		}
		received, err := finance.ReceivedCents(ctx, tx, o.ID)
		if err != nil {
			return nil, err
		}
		c, err := customers.Get(ctx, tx, o.CustomerID)
		if err != nil {
			return nil, err
		}
		var stop *int
		if pos, ok := positions[d.ID]; ok {
			stop = &pos
		}
		items := make([]Item, 0, len(contents[o.ID].Items))
		for _, it := range contents[o.ID].Items {
			items = append(items, Item{Description: it.Description, Quantity: it.Quantity})
		}
		out = append(out, Task{
			StopPosition: stop,
			Delivery:     d, OrderStatus: o.Status, Address: o.Address, TotalCents: o.TotalCents,
			PaymentMethod: o.PaymentMethod, PaymentStatus: o.PaymentStatus, ReceivedCents: received,
			CustomerName: c.Name, CustomerPhone: c.Phone,
			Items: items, Notes: contents[o.ID].Notes,
		})
	}
	// Primeiro a sequência da rota; o que estiver fora dela vai para o fim.
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].StopPosition, out[j].StopPosition
		return a != nil && (b == nil || *a < *b)
	})
	return out, nil
}
