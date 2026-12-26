// Package retention apaga os dados temporários com prazo vencido (D-15). Os pontos da porta e o
// trajeto têm as próprias rotinas, em observations e tracking.
package retention

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

// Rule é o prazo de uma tabela. O mesmo prazo está na política expired_purge dela (migration 00021);
// mudar um exige mudar o outro.
type Rule struct {
	Name string // como aparece no registro da limpeza
	Keep string // prazo, em palavras
	sql  string
}

var Rules = []Rule{
	{"registros de login", "6 meses depois de vencer",
		`DELETE FROM app.sessions WHERE expires_at < now() - interval '6 months'`},
	{"respostas contra repetição", "ao vencer, em 24 horas",
		`DELETE FROM app.idempotency_keys WHERE expires_at < now()`},
	{"links de pedido", "30 dias depois de vencer",
		`DELETE FROM app.order_links WHERE expires_at < now() - interval '30 days'`},
	{"links de acesso", "30 dias depois de vencer",
		`DELETE FROM app.access_links WHERE expires_at < now() - interval '30 days'`},
	{"contadores de login", "1 dia sem uso",
		`DELETE FROM app.login_throttle WHERE window_start < now() - interval '1 day'`},
}

// Purge apaga o que venceu, em todos os estabelecimentos, e devolve quantas linhas saíram. Só funciona
// numa transação do papel delivery_migrator; a aplicação não tem permissão de apagar.
func (r Rule) Purge(ctx context.Context, tx pgx.Tx) (int64, error) {
	if _, err := tx.Exec(ctx, `SELECT set_config('app.expired_purge', 'on', true)`); err != nil {
		return 0, apperr.FromDB(err)
	}
	tag, err := tx.Exec(ctx, r.sql)
	if err != nil {
		return 0, apperr.FromDB(err)
	}
	return tag.RowsAffected(), nil
}
