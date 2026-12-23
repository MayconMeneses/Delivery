package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

// ChangePassword troca a senha do próprio usuário, que precisa informar a atual.
//
// Efeitos, todos na mesma transação:
//   - as outras sessões do usuário caem em todos os estabelecimentos dele;
//   - a sessão atual continua, mas com token novo (quem tiver copiado o cookie antigo perde o acesso);
//   - a troca fica na auditoria, sem nenhuma senha.
//
// Senha atual errada responde ErrInvalid, e não ErrUnauthenticated: a sessão continua boa.
func (s *Service) ChangePassword(ctx context.Context, token, current, next string) (LoginResult, error) {
	var p Principal
	if err := s.InSession(ctx, token, access.SessionsSelf, func(_ context.Context, _ pgx.Tx, q Principal) error {
		p = q
		return nil
	}); err != nil {
		return LoginResult{}, err
	}
	if current == "" {
		return LoginResult{}, apperr.New(apperr.ErrInvalid, "informe a senha atual")
	}
	if current == next {
		return LoginResult{}, apperr.New(apperr.ErrInvalid, "a senha nova precisa ser diferente da atual")
	}
	hash, err := access.HashPassword(next)
	if errors.Is(err, access.ErrWeakPassword) {
		return LoginResult{}, apperr.New(apperr.ErrInvalid, "%v", err)
	}
	if err != nil {
		return LoginResult{}, err
	}

	// Limite próprio, por usuário: sessão roubada não vira adivinhação de senha, nem trava o login do dono.
	key := "p:" + p.UserID
	if err := s.throttleKeys(ctx, []throttleKey{{key, s.EmailLimit}}); err != nil {
		return LoginResult{}, err
	}

	newTok, err := newToken()
	if err != nil {
		return LoginResult{}, err
	}
	var exp time.Time
	err = s.raw(ctx, map[string]string{"app.user_id": p.UserID}, func(tx pgx.Tx) error {
		// Trava o usuário ANTES das sessões: duas trocas ao mesmo tempo entram em fila, sem impasse.
		// O login pega FOR SHARE nesta linha antes de criar a sessão, então não escapa da troca.
		var stored string
		if err := tx.QueryRow(ctx, `SELECT password_hash FROM app.users WHERE id = $1 FOR NO KEY UPDATE`, p.UserID).
			Scan(&stored); err != nil {
			return apperr.FromDB(err)
		}
		// Confere de novo: a sessão pode ter caído enquanto esperava a trava.
		q, err := sessionPrincipal(ctx, tx, token)
		if err != nil {
			return err
		}
		ok, err := access.VerifyPassword(current, stored)
		if err != nil {
			return err
		}
		if !ok {
			return apperr.New(apperr.ErrInvalid, "a senha atual não confere")
		}
		if _, err := tx.Exec(ctx, `UPDATE app.users SET password_hash = $2 WHERE id = $1`, q.UserID, hash); err != nil {
			return apperr.FromDB(err)
		}
		if err := revokeOtherSessions(ctx, tx, q); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE app.sessions SET token_hash = $2 WHERE id = $1 RETURNING expires_at`,
			q.SessionID, HashToken(newTok)).Scan(&exp); err != nil {
			return apperr.FromDB(err)
		}
		p = q
		return audit.Record(ctx, tx, q.UserID, "user.password_changed", "user", q.UserID, nil, nil)
	})
	if err != nil {
		return LoginResult{}, err
	}
	// A troca já valeu: falha ao zerar o contador não pode virar erro para o usuário.
	_ = s.resetThrottleKey(ctx, key)
	return LoginResult{Token: newTok, Principal: p, ExpiresAt: exp}, nil
}

// revokeOtherSessions derruba as demais sessões do usuário. O RLS só deixa alterar sessões do
// estabelecimento corrente, então passa por cada vínculo e volta ao original no fim.
func revokeOtherSessions(ctx context.Context, tx pgx.Tx, p Principal) error {
	rows, err := tx.Query(ctx, `SELECT tenant_id::text FROM app.memberships WHERE user_id = $1 ORDER BY tenant_id`, p.UserID)
	if err != nil {
		return err
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, t := range tenants {
		if err := setConfig(ctx, tx, "app.tenant_id", t); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE app.sessions SET revoked_at = now(), revoked_by = $1, revoke_reason = 'troca de senha'
			 WHERE user_id = $1 AND id <> $2 AND revoked_at IS NULL`, p.UserID, p.SessionID); err != nil {
			return apperr.FromDB(err)
		}
	}
	return setConfig(ctx, tx, "app.tenant_id", p.TenantID)
}
