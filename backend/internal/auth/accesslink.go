package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

// Link de acesso (D-14): a pessoa abre e escolhe a própria senha, no primeiro acesso ou quando
// esquece. Vale 24 horas e uma única vez. O código aparece só na criação; o banco guarda o hash.
//
// Ordem de trava, igual em toda troca de acesso: usuário -> sessões -> entregador -> vínculo -> link.

// AccessLink é a resposta de quem gerou o link, com o que a tela precisa para montar a mensagem.
type AccessLink struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
	StoreName string    `json:"store_name"`
	Name      string    `json:"name"`
	Phone     string    `json:"phone"`
}

// AccessLinkView é o que vê quem abre o link, antes de escolher a senha.
type AccessLinkView struct {
	StoreName string   `json:"store_name"`
	Name      string   `json:"name"`
	Logins    []string `json:"logins"` // com o que a pessoa entra: e-mail, celular ou os dois
}

var errLinkGone = apperr.New(apperr.ErrNotFound, "link não encontrado ou já usado")

// errElsewhere: a identidade é uma só em todos os estabelecimentos. Deixar um deles trocar a senha
// ou o contato de quem também trabalha em outro entregaria a conta da pessoa lá.
var errElsewhere = apperr.New(apperr.ErrConflict, "esta pessoa também usa o sistema em outro estabelecimento: só ela pode mudar a própria senha e o contato")

// CheckOnlyHere recusa se a pessoa tem vínculo (mesmo encerrado) em outro estabelecimento. O RLS
// esconde os vínculos de fora, então a consulta é feita no contexto da própria pessoa.
func CheckOnlyHere(ctx context.Context, tx pgx.Tx, userID string) error {
	var elsewhere bool
	if err := AsUser(ctx, tx, userID, func() error {
		return tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM app.memberships
			 WHERE user_id = $1 AND tenant_id IS DISTINCT FROM app.current_tenant())`, userID).Scan(&elsewhere)
	}); err != nil {
		return apperr.FromDB(err)
	}
	if elsewhere {
		return errElsewhere
	}
	return nil
}

// AsUser roda fn com a pessoa como usuário corrente do banco e devolve o contexto ao que era.
// Quem chama já conferiu a autorização; a auditoria continua com o autor de verdade.
func AsUser(ctx context.Context, tx pgx.Tx, userID string, fn func() error) error {
	var prev string
	if err := tx.QueryRow(ctx, `SELECT coalesce(current_setting('app.user_id', true), '')`).Scan(&prev); err != nil {
		return err
	}
	if err := setConfig(ctx, tx, "app.user_id", userID); err != nil {
		return err
	}
	if err := fn(); err != nil {
		return err // a transação inteira é desfeita
	}
	return setConfig(ctx, tx, "app.user_id", prev)
}

// CreateAccessLink gera o link de uma pessoa da equipe e cancela o anterior.
func CreateAccessLink(ctx context.Context, tx pgx.Tx, p Principal, userID string) (AccessLink, error) {
	var out AccessLink
	var role string
	var active bool
	err := tx.QueryRow(ctx, `
		SELECT m.role, m.revoked_at IS NULL, u.name, coalesce(u.phone, ''), t.name
		  FROM app.memberships m
		  JOIN app.users u ON u.id = m.user_id
		  JOIN app.tenants t ON t.id = m.tenant_id
		 WHERE m.tenant_id = app.current_tenant() AND m.user_id = $1
		   FOR SHARE OF m`, userID).Scan(&role, &active, &out.Name, &out.Phone, &out.StoreName)
	if err != nil {
		return AccessLink{}, apperr.FromDB(err)
	}
	if !access.Manages(p.Role, role) {
		return AccessLink{}, apperr.New(apperr.ErrForbidden, "seu perfil não pode gerar o acesso desta pessoa")
	}
	if !active {
		return AccessLink{}, apperr.New(apperr.ErrConflict, "esta pessoa está desativada; reative antes de gerar o acesso")
	}
	if err := CheckOnlyHere(ctx, tx, userID); err != nil {
		return AccessLink{}, err
	}
	if err := RevokeAccessLinks(ctx, tx, userID); err != nil {
		return AccessLink{}, err
	}
	if out.Code, err = newToken(); err != nil {
		return AccessLink{}, err
	}
	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO app.access_links (user_id, code_hash, created_by) VALUES ($1, $2, $3)
		RETURNING id::text, expires_at`, userID, HashToken(out.Code), p.UserID).Scan(&id, &out.ExpiresAt)
	if err != nil {
		return AccessLink{}, apperr.FromDB(err)
	}
	return out, audit.Record(ctx, tx, p.UserID, "access_link.created", "user", userID, nil, map[string]string{"link_id": id})
}

// RevokeAccessLinks cancela o link pendente da pessoa neste estabelecimento.
func RevokeAccessLinks(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := tx.Exec(ctx, `
		UPDATE app.access_links SET revoked_at = now()
		 WHERE tenant_id = app.current_tenant() AND user_id = $1 AND used_at IS NULL AND revoked_at IS NULL`, userID)
	return apperr.FromDB(err)
}

// openLink encontra o link pelo código e põe o estabelecimento e a pessoa no contexto. Inválido, vencido,
// usado, cancelado ou de pessoa desativada: a mesma resposta.
func openLink(ctx context.Context, tx pgx.Tx, code string) (linkID, userID string, err error) {
	var tenantID string
	err = tx.QueryRow(ctx, `
		SELECT id::text, tenant_id::text, user_id::text FROM app.access_links
		 WHERE code_hash = $1 AND used_at IS NULL AND revoked_at IS NULL AND expires_at > now()`, HashToken(code)).
		Scan(&linkID, &tenantID, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", errLinkGone
	}
	if err != nil {
		return "", "", apperr.FromDB(err)
	}
	if err := setConfig(ctx, tx, "app.tenant_id", tenantID); err != nil {
		return "", "", err
	}
	return linkID, userID, setConfig(ctx, tx, "app.user_id", userID)
}

func validCode(code string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(code)
	return err == nil && len(b) == 32
}

// LookupAccessLink mostra de quem é o link, sem gastá-lo.
func (s *Service) LookupAccessLink(ctx context.Context, code string) (AccessLinkView, error) {
	if !validCode(code) {
		return AccessLinkView{}, errLinkGone
	}
	var v AccessLinkView
	err := s.raw(ctx, map[string]string{"app.access_link_hash": HashToken(code)}, func(tx pgx.Tx) error {
		_, uid, err := openLink(ctx, tx, code)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			SELECT t.name, u.name, array_remove(ARRAY[u.phone, u.email], NULL)
			  FROM app.memberships m
			  JOIN app.users u ON u.id = m.user_id
			  JOIN app.tenants t ON t.id = m.tenant_id
			 WHERE m.tenant_id = app.current_tenant() AND m.user_id = $1
			   AND m.revoked_at IS NULL AND u.disabled_at IS NULL`, uid).Scan(&v.StoreName, &v.Name, &v.Logins)
		if errors.Is(err, pgx.ErrNoRows) {
			return errLinkGone
		}
		return apperr.FromDB(err)
	})
	return v, err
}

// UseAccessLink grava a senha escolhida, gasta o link e derruba as sessões da pessoa. Não cria
// sessão: quem abriu o link entra em seguida pela tela de login.
func (s *Service) UseAccessLink(ctx context.Context, code, password string) error {
	view, err := s.LookupAccessLink(ctx, code) // antes do hash, que é caro
	if err != nil {
		return err
	}
	hash, err := access.HashPassword(password)
	if errors.Is(err, access.ErrWeakPassword) {
		return apperr.New(apperr.ErrInvalid, "%v", err)
	}
	if err != nil {
		return err
	}
	err = s.raw(ctx, map[string]string{"app.access_link_hash": HashToken(code)}, func(tx pgx.Tx) error {
		linkID, uid, err := openLink(ctx, tx, code)
		if err != nil {
			return err
		}
		// Trava o usuário: login e outra troca de senha esperam (ver ChangePassword).
		if _, err := tx.Exec(ctx, `SELECT 1 FROM app.users WHERE id = $1 FOR NO KEY UPDATE`, uid); err != nil {
			return apperr.FromDB(err)
		}
		// O link só existe para quem trabalha num lugar só; confere de novo aqui.
		if err := CheckOnlyHere(ctx, tx, uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE app.sessions SET revoked_at = now(), revoked_by = $1, revoke_reason = 'senha redefinida pelo link'
			 WHERE user_id = $1 AND revoked_at IS NULL`, uid); err != nil {
			return apperr.FromDB(err)
		}
		var active bool
		if err := tx.QueryRow(ctx, `
			SELECT revoked_at IS NULL FROM app.memberships
			 WHERE tenant_id = app.current_tenant() AND user_id = $1 FOR SHARE`, uid).Scan(&active); err != nil {
			return apperr.FromDB(err)
		}
		if !active {
			return errLinkGone
		}
		// Uso único: com dois pedidos ao mesmo tempo, o segundo espera aqui e não encontra mais.
		tag, err := tx.Exec(ctx, `
			UPDATE app.access_links SET used_at = now()
			 WHERE id = $1 AND used_at IS NULL AND revoked_at IS NULL AND expires_at > now()`, linkID)
		if err != nil {
			return apperr.FromDB(err)
		}
		if tag.RowsAffected() != 1 {
			return errLinkGone
		}
		tag, err = tx.Exec(ctx, `
			UPDATE app.users SET password_hash = $2, password_set_at = now() WHERE id = $1 AND disabled_at IS NULL`, uid, hash)
		if err != nil {
			return apperr.FromDB(err)
		}
		if tag.RowsAffected() != 1 {
			return errLinkGone
		}
		return audit.Record(ctx, tx, uid, "user.password_set_by_link", "user", uid, nil, map[string]string{"link_id": linkID})
	})
	if err != nil {
		return err
	}
	for _, login := range view.Logins { // quem errou a senha até travar já pode entrar
		_ = s.resetThrottle(ctx, login)
	}
	return nil
}

// ResetOwnerPassword é do operador da plataforma (cmd/tenant): o proprietário que esqueceu a senha
// não tem quem gere o link dele. Derruba as sessões em todos os estabelecimentos da pessoa.
func (s *Service) ResetOwnerPassword(ctx context.Context, login, password string) error {
	email, phone := access.ParseLogin(login)
	hash, err := access.HashPassword(password)
	if err != nil {
		return err
	}
	err = s.raw(ctx, map[string]string{"app.auth_email": email, "app.auth_phone": phone}, func(tx pgx.Tx) error {
		var uid string
		err := tx.QueryRow(ctx, `SELECT id::text FROM app.users WHERE email = nullif($1, '') OR phone = nullif($2, '')`, email, phone).Scan(&uid)
		if err != nil {
			return apperr.FromDB(err)
		}
		if err := setConfig(ctx, tx, "app.user_id", uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM app.users WHERE id = $1 FOR NO KEY UPDATE`, uid); err != nil {
			return apperr.FromDB(err)
		}
		rows, err := tx.Query(ctx, `SELECT tenant_id::text, role = 'owner' AND revoked_at IS NULL FROM app.memberships WHERE user_id = $1`, uid)
		if err != nil {
			return apperr.FromDB(err)
		}
		type link struct {
			Tenant string
			Owner  bool
		}
		links, err := pgx.CollectRows(rows, pgx.RowToStructByPos[link])
		if err != nil {
			return apperr.FromDB(err)
		}
		owner := false
		for _, l := range links {
			owner = owner || l.Owner
		}
		if !owner {
			return apperr.New(apperr.ErrInvalid, "esta pessoa não é proprietária: o acesso dela é gerado na tela Equipe")
		}
		if _, err := tx.Exec(ctx, `UPDATE app.users SET password_hash = $2, password_set_at = now() WHERE id = $1`, uid, hash); err != nil {
			return apperr.FromDB(err)
		}
		for _, l := range links {
			if err := setConfig(ctx, tx, "app.tenant_id", l.Tenant); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE app.sessions SET revoked_at = now(), revoke_reason = 'senha redefinida pelo operador'
				 WHERE user_id = $1 AND revoked_at IS NULL`, uid); err != nil {
				return apperr.FromDB(err)
			}
			if err := audit.Record(ctx, tx, "", "user.password_reset_by_operator", "user", uid, nil, nil); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	_ = s.resetThrottle(ctx, email+phone)
	return nil
}
