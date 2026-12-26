package orders

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

// Contents é o que o cliente pediu: itens na ordem digitada e a observação do pedido.
// Fica fora de Order de propósito: Order vai inteiro para a auditoria, e a observação pode ter dado pessoal.
type Contents struct {
	Items []Item `json:"items"`
	Notes string `json:"notes"`
}

// ListContents busca o conteúdo de vários pedidos do tenant corrente de uma vez.
func ListContents(ctx context.Context, tx pgx.Tx, orderIDs []string) (map[string]Contents, error) {
	rows, err := tx.Query(ctx, `
		SELECT o.id, o.notes, i.description, i.quantity, i.unit_price_cents
		  FROM app.orders o
		  JOIN app.order_items i ON i.tenant_id = o.tenant_id AND i.order_id = o.id
		 WHERE o.id = ANY($1::uuid[])
		 ORDER BY o.id, i.position`, orderIDs)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := make(map[string]Contents, len(orderIDs))
	for rows.Next() {
		var id, notes string
		var it Item
		if err := rows.Scan(&id, &notes, &it.Description, &it.Quantity, &it.UnitPriceCents); err != nil {
			return nil, apperr.FromDB(err)
		}
		c := out[id]
		c.Notes = notes
		c.Items = append(c.Items, it)
		out[id] = c
	}
	return out, apperr.FromDB(rows.Err())
}
