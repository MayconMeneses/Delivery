package observations

import (
	"context"

	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/jackc/pgx/v5"
)

// RetentionDays é o prazo de guarda de pontos pendentes ou recusados. O mesmo
// prazo está na política retention_purge (migration 00005); mudar um exige mudar o outro.
const RetentionDays = 180

// PurgeExpired apaga, em todos os tenants, os pontos pendentes ou recusados mais
// antigos que RetentionDays. Só funciona numa transação do papel delivery_migrator;
// a aplicação (delivery_app) não tem permissão de apagar. Devolve quantos pontos
// foram apagados por tenant.
func PurgeExpired(ctx context.Context, tx pgx.Tx) (map[string]int64, error) {
	if _, err := tx.Exec(ctx, `SELECT set_config('app.retention_purge', 'on', true)`); err != nil {
		return nil, apperr.FromDB(err)
	}
	rows, err := tx.Query(ctx, `
		WITH gone AS (
			DELETE FROM app.address_observations
			WHERE status IN ('pending', 'rejected')
			  AND observed_at < now() - make_interval(days => $1)
			RETURNING tenant_id
		)
		SELECT tenant_id::text, count(*) FROM gone GROUP BY tenant_id`, RetentionDays)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	out := map[string]int64{}
	for rows.Next() {
		var tenant string
		var n int64
		if err := rows.Scan(&tenant, &n); err != nil {
			rows.Close()
			return nil, apperr.FromDB(err)
		}
		out[tenant] = n
	}
	return out, apperr.FromDB(rows.Err())
}
