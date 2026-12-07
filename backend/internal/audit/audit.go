// Package audit grava a trilha de auditoria das ações de impacto.
// O papel da aplicação só tem SELECT e INSERT em audit_log: o registro é imutável para ele.
package audit

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

// Record grava uma entrada no tenant corrente da transação.
func Record(ctx context.Context, tx pgx.Tx, actorUserID, action, entity, entityID string, before, after any) error {
	b, err := marshal(before)
	if err != nil {
		return err
	}
	a, err := marshal(after)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO app.audit_log (actor_user_id, action, entity, entity_id, before, after)
		VALUES (nullif($1, '')::uuid, $2, $3, nullif($4, '')::uuid, $5, $6)`,
		actorUserID, action, entity, entityID, b, a)
	return apperr.FromDB(err)
}

func marshal(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}
