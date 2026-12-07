// Package tenancy cria tenants, usuários e vínculos de acesso.
package tenancy

import (
	"context"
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

type NewUser struct {
	Email    string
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

// CreateUser cria a identidade global. O ID vem do Go porque a política de leitura
// de users ainda não enxerga um usuário sem vínculo (sem RETURNING).
func CreateUser(ctx context.Context, tx pgx.Tx, u NewUser) (string, error) {
	email := strings.ToLower(strings.TrimSpace(u.Email))
	if !strings.Contains(email, "@") || strings.TrimSpace(u.Name) == "" {
		return "", apperr.New(apperr.ErrInvalid, "e-mail e nome são obrigatórios")
	}
	hash, err := access.HashPassword(u.Password)
	if err != nil {
		return "", apperr.New(apperr.ErrInvalid, "%v", err)
	}
	id := ids.New()
	_, err = tx.Exec(ctx, `INSERT INTO app.users (id, email, name, password_hash) VALUES ($1, $2, $3, $4)`,
		id, email, strings.TrimSpace(u.Name), hash)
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
