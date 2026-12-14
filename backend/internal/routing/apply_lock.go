package routing

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

// sameOpenDeliveries: o entregador continua exatamente com as entregas do retrato, nas
// mesmas versões. Qualquer passo dado (coleta, saída, conclusão) muda a versão e recusa a
// proposta; isso inclui as paradas congeladas.
func sameOpenDeliveries(ctx context.Context, tx pgx.Tx, c Courier) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT id, version FROM app.deliveries
		 WHERE courier_id = $1 AND status IN ('assigned', 'picked_up', 'in_transit')`, c.ID)
	if err != nil {
		return false, apperr.FromDB(err)
	}
	defer rows.Close()
	want := map[string]int32{}
	for _, h := range c.Open {
		want[h.DeliveryID] = h.Version
	}
	n := 0
	for rows.Next() {
		var h Held
		if err := rows.Scan(&h.DeliveryID, &h.Version); err != nil {
			return false, apperr.FromDB(err)
		}
		if v, ok := want[h.DeliveryID]; !ok || v != h.Version {
			return false, nil
		}
		n++
	}
	return n == len(want), apperr.FromDB(rows.Err())
}

type row struct {
	id, status, courier string
	version             int32
}

// eachRow exige que todos os ids existam e que cada linha continue como no retrato.
func eachRow(ctx context.Context, tx pgx.Tx, q string, ids []string, what string, same func(row) bool) error {
	rows, err := tx.Query(ctx, q, ids)
	if err != nil {
		return apperr.FromDB(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.status, &r.version, &r.courier); err != nil {
			return apperr.FromDB(err)
		}
		if !same(r) {
			return stale(what)
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return apperr.FromDB(err)
	}
	if n != len(ids) {
		return stale(what)
	}
	return nil
}
