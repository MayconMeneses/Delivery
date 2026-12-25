// Package tenancy cria tenants, usuários e vínculos de acesso.
package tenancy

import (
	"context"
	"crypto/rand"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/platform/db"
	"github.com/delivery/backend/internal/platform/ids"
)

var validRoles = map[string]bool{
	"owner": true, "manager": true, "dispatcher": true, "attendant": true, "courier": true, "auditor": true,
}

// NewUser: a pessoa entra com e-mail ou celular (ao menos um). Sem senha, ela mesma escolhe depois,
// pelo link de acesso.
type NewUser struct {
	Email    string
	Phone    string
	Name     string
	Password string
}

// Provisioned identifica o tenant criado e seu proprietário.
type Provisioned struct {
	TenantID string
	OwnerID  string
}

// Provision cria o tenant e o usuário proprietário numa única transação.
// O ID do tenant é gerado aqui e vira o contexto da transação; a política
// de tenants só aceita inserir a linha cujo id é o tenant corrente.
func Provision(ctx context.Context, pool *pgxpool.Pool, tenantName string, owner NewUser) (Provisioned, error) {
	tenantID := ids.New()
	var out Provisioned
	err := db.InTenant(ctx, pool, db.Scope{TenantID: tenantID}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO app.tenants (id, name) VALUES ($1, $2)`, tenantID, tenantName); err != nil {
			return apperr.FromDB(err)
		}
		uid, err := CreateUser(ctx, tx, owner)
		if err != nil {
			return err
		}
		if err := AddMember(ctx, tx, "", uid, "owner"); err != nil {
			return err
		}
		out = Provisioned{TenantID: tenantID, OwnerID: uid}
		return audit.Record(ctx, tx, uid, "tenant.provisioned", "tenant", tenantID, nil, map[string]string{"name": tenantName})
	})
	return out, err
}

// Contact valida e normaliza o que a pessoa usa para entrar.
func Contact(rawEmail, rawPhone string) (email, phone string, err error) {
	email, phone = access.NormalizeEmail(rawEmail), access.NormalizePhone(rawPhone)
	switch {
	case email == "" && strings.TrimSpace(rawEmail) != "":
		return "", "", apperr.New(apperr.ErrInvalid, "e-mail inválido")
	case phone == "" && strings.TrimSpace(rawPhone) != "":
		return "", "", apperr.New(apperr.ErrInvalid, "celular inválido: informe o DDD e os 9 números")
	case email == "" && phone == "":
		return "", "", apperr.New(apperr.ErrInvalid, "informe o e-mail ou o celular")
	}
	return email, phone, nil
}

// CreateUser cria a identidade global. O ID vem do Go porque a política de leitura
// de users ainda não enxerga um usuário sem vínculo (sem RETURNING).
func CreateUser(ctx context.Context, tx pgx.Tx, u NewUser) (string, error) {
	email, phone, err := Contact(u.Email, u.Phone)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(u.Name) == "" {
		return "", apperr.New(apperr.ErrInvalid, "nome é obrigatório")
	}
	// Sem senha, grava a de um segredo descartado: o login recusa no mesmo tempo dos outros e não
	// revela que a conta existe.
	password := u.Password
	if password == "" {
		password = rand.Text()
	}
	hash, err := access.HashPassword(password)
	if err != nil {
		return "", apperr.New(apperr.ErrInvalid, "%v", err)
	}
	id := ids.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO app.users (id, email, phone, name, password_hash, password_set_at)
		VALUES ($1, nullif($2, ''), nullif($3, ''), $4, $5, CASE WHEN $6 THEN now() END)`,
		id, email, phone, strings.TrimSpace(u.Name), hash, u.Password != "")
	if err != nil {
		return "", apperr.FromDB(err)
	}
	return id, nil
}

// AddMember vincula um usuário ao tenant corrente com um perfil.
func AddMember(ctx context.Context, tx pgx.Tx, actorUserID, userID, role string) error {
	if !validRoles[role] {
		return apperr.New(apperr.ErrInvalid, "perfil desconhecido: %s", role)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO app.memberships (user_id, role) VALUES ($1, $2)`, userID, role); err != nil {
		return apperr.FromDB(err)
	}
	return audit.Record(ctx, tx, actorUserID, "membership.created", "user", userID, nil, map[string]string{"role": role})
}
