// Package idempotency garante que repetir um comando não repita seu efeito (invariante 7).
//
// Escopo da chave: (tenant, usuário que executa, chave). A chave fica vinculada à
// operação e ao hash do conteúdo. Reenvio igual devolve a resposta gravada; mesma
// chave com conteúdo ou operação diferente gera ErrIdempotencyMismatch.
// A chave é gravada na mesma transação do efeito: se o comando falhar, nada fica gravado
// e o cliente pode tentar de novo com a mesma chave.
// Reenvios simultâneos esperam o bloqueio da linha e então recebem a resposta gravada.
// Chaves vencidas (expires_at) saem na limpeza diária (internal/retention, D-15).
package idempotency

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

// Run executa fn uma única vez por chave. Devolve a resposta em JSON e se ela foi reaproveitada.
func Run(ctx context.Context, tx pgx.Tx, actorUserID, key, operation string, request any, fn func() (any, error)) ([]byte, bool, error) {
	if actorUserID == "" {
		return nil, false, apperr.New(apperr.ErrInvalid, "idempotência exige usuário autenticado")
	}
	if len(key) < 8 || len(key) > 200 {
		return nil, false, apperr.New(apperr.ErrInvalid, "Idempotency-Key deve ter de 8 a 200 caracteres")
	}
	reqJSON, err := json.Marshal(request)
	if err != nil {
		return nil, false, err
	}
	sum := sha256.Sum256(reqJSON)
	hash := hex.EncodeToString(sum[:])

	tag, err := tx.Exec(ctx, `
		INSERT INTO app.idempotency_keys (actor_user_id, key, operation, request_hash)
		VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		actorUserID, key, operation, hash)
	if err != nil {
		return nil, false, apperr.FromDB(err)
	}
	if tag.RowsAffected() == 0 {
		var storedOp, storedHash string
		var resp []byte
		err := tx.QueryRow(ctx, `
			SELECT operation, request_hash, response FROM app.idempotency_keys
			WHERE tenant_id = app.current_tenant() AND actor_user_id = $1 AND key = $2`,
			actorUserID, key).Scan(&storedOp, &storedHash, &resp)
		if err != nil {
			return nil, false, apperr.FromDB(err)
		}
		if storedOp != operation || storedHash != hash {
			return nil, false, apperr.ErrIdempotencyMismatch
		}
		if resp == nil {
			return nil, false, apperr.New(apperr.ErrConflict, "comando com esta chave ainda em processamento")
		}
		return resp, true, nil
	}

	result, err := fn()
	if err != nil {
		return nil, false, err
	}
	body, err := json.Marshal(result)
	if err != nil {
		return nil, false, err
	}
	// Devolve a forma gravada (jsonb normalizado) para que o primeiro envio e os
	// reenvios recebam exatamente os mesmos bytes.
	var stored []byte
	if err := tx.QueryRow(ctx, `
		UPDATE app.idempotency_keys SET response = $3
		WHERE tenant_id = app.current_tenant() AND actor_user_id = $1 AND key = $2
		RETURNING response`,
		actorUserID, key, body).Scan(&stored); err != nil {
		return nil, false, apperr.FromDB(err)
	}
	return stored, false, nil
}
