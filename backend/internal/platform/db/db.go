// Package db define o ciclo do contexto de tenant: um contexto por transação.
//
// O tenant e o usuário são gravados com set_config(..., true), que vale só até o
// fim da transação. Assim, uma conexão devolvida ao pool não carrega o tenant
// anterior. Sem contexto, as políticas RLS não liberam nenhuma linha privada.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // driver database/sql usado pelo goose
	"github.com/pressly/goose/v3"

	"github.com/delivery/backend/migrations"
)

// Scope é o contexto de autorização já validado pelo backend.
// Nunca deve ser montado a partir de um identificador enviado pelo cliente sem
// verificação de vínculo (seção 10 da diretriz).
type Scope struct {
	TenantID string
	UserID   string
}

// ErrNoTenant é devolvido quando se tenta abrir uma transação privada sem tenant.
var ErrNoTenant = errors.New("db: contexto de tenant ausente")

// InTenant executa fn numa transação com o contexto de tenant e de usuário definido.
func InTenant(ctx context.Context, pool *pgxpool.Pool, s Scope, fn func(pgx.Tx) error) error {
	if s.TenantID == "" {
		return ErrNoTenant
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`SELECT set_config('app.tenant_id', $1, true), set_config('app.user_id', $2, true)`,
		s.TenantID, s.UserID); err != nil {
		return fmt.Errorf("definir contexto: %w", err)
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Migrate aplica as migrations pendentes. Deve receber a DSN do papel delivery_migrator.
func Migrate(ctx context.Context, migratorDSN string) error {
	sqlDB, err := sql.Open("pgx", migratorDSN)
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		return err
	}
	defer provider.Close()
	_, err = provider.Up(ctx)
	return err
}
