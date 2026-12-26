package scenarios

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/ids"
	"github.com/delivery/backend/internal/retention"
)

// expiredTable grava uma linha vencida e outra logo antes do prazo. $1 = identificador (hexadecimal) e
// $2 = há quanto tempo venceu (contador: há quanto tempo a janela abriu); mark é a coluna do identificador.
type expiredTable struct{ name, mark, insert, old, recent string }

func expiredTables(f fixture) []expiredTable {
	link := func(table, col, id string) string {
		return `INSERT INTO app.` + table + ` (` + col + `, created_by, code_hash, created_at, expires_at)
			VALUES ('` + id + `', app.current_user_id(), repeat($1, 2), now() - $2::interval - interval '1 hour', now() - $2::interval)`
	}
	return []expiredTable{
		{"sessions", "token_hash", `INSERT INTO app.sessions (id, user_id, token_hash, created_at, expires_at, ip)
			VALUES (gen_random_uuid(), app.current_user_id(), repeat($1, 2), now() - $2::interval - interval '12 hours', now() - $2::interval, '192.0.2.1')`,
			"6 months 1 hour", "5 months 27 days"},
		{"idempotency_keys", "key", `INSERT INTO app.idempotency_keys (actor_user_id, key, operation, request_hash, expires_at)
			VALUES (app.current_user_id(), repeat($1, 2), 'teste', 'x', now() - $2::interval)`,
			"1 hour", "-1 hour"},
		{"order_links", "code_hash", link("order_links", "order_id", f.order.ID), "30 days 1 hour", "29 days 23 hours"},
		{"access_links", "code_hash", link("access_links", "user_id", f.courierUA), "30 days 1 hour", "29 days 23 hours"},
		{"login_throttle", "key", `INSERT INTO app.login_throttle (key, attempts, window_start)
			VALUES (repeat($1, 2), 1, now() - $2::interval)`,
			"25 hours", "23 hours"},
	}
}

// D-15: só sai o que passou do prazo, só pelo papel da limpeza e só com a marca dela.
func TestExpiredDataRetention(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "prazo")
	conn := migratorConn(t)
	tables := expiredTables(f)
	if len(tables) != len(retention.Rules) {
		t.Fatalf("%d tabelas testadas e %d regras", len(tables), len(retention.Rules))
	}
	hex32 := func() string { return strings.ReplaceAll(ids.New(), "-", "") }
	type pair struct{ old, recent string }
	marks := map[string]pair{}
	all := []string{}
	for _, tb := range tables {
		p := pair{hex32(), hex32()}
		marks[tb.name] = p
		all = append(all, strings.Repeat(p.old, 2), strings.Repeat(p.recent, 2))
	}
	// inScope abre a transação com o estabelecimento, a pessoa e os contadores deste teste.
	inScope := func(fn func(pgx.Tx) error) error {
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true), set_config('app.user_id', $2, true),
				set_config('app.throttle_keys', $3, true)`, f.tenantID, f.ownerID, strings.Join(all, ",")); err != nil {
				return err
			}
			return fn(tx)
		})
	}
	exists := func(tb expiredTable, mark string) bool {
		t.Helper()
		var n int
		if err := inScope(func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM app.`+tb.name+` WHERE `+tb.mark+` = repeat($1, 2)`, mark).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}

	for _, tb := range tables {
		p := marks[tb.name]
		// Um link de acesso pendente por pessoa: o segundo entra já cancelado.
		if err := inScope(func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, tb.insert, p.old, tb.old); err != nil {
				return err
			}
			if tb.name == "access_links" {
				if _, err := tx.Exec(ctx, `UPDATE app.access_links SET revoked_at = now() WHERE user_id = $1`, f.courierUA); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, tb.insert, p.recent, tb.recent)
			return err
		}); err != nil {
			t.Fatalf("%s: preparar: %v", tb.name, err)
		}

		// A aplicação não apaga, nem com a marca.
		if err := pgx.BeginFunc(ctx, appPool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.expired_purge', 'on', true)`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM app.`+tb.name)
			return err
		}); err == nil || !strings.Contains(err.Error(), "42501") {
			t.Fatalf("%s: delivery_app apagou: %v", tb.name, err)
		}

		// Sem a marca, o papel da limpeza não apaga nada.
		if tag, err := conn.Exec(ctx, `DELETE FROM app.`+tb.name); err != nil || tag.RowsAffected() != 0 {
			t.Fatalf("%s: sem a marca apagou %d (%v)", tb.name, tag.RowsAffected(), err)
		}
		if !exists(tb, p.old) {
			t.Fatalf("%s: o vencido sumiu antes da limpeza", tb.name)
		}

		// Com a marca, mas pedindo tudo: a política segura o que está no prazo.
		if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.expired_purge', 'on', true)`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM app.`+tb.name)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if exists(tb, p.old) || !exists(tb, p.recent) {
			t.Fatalf("%s: apagar tudo: vencido ficou = %v, recente ficou = %v", tb.name, exists(tb, p.old), exists(tb, p.recent))
		}
	}

	// A rotina de verdade, com um vencido novo em cada tabela.
	for i, r := range retention.Rules {
		tb, p := tables[i], marks[tables[i].name]
		if err := inScope(func(tx pgx.Tx) error {
			if tb.name == "access_links" {
				if _, err := tx.Exec(ctx, `UPDATE app.access_links SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, f.courierUA); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, tb.insert, p.old, tb.old)
			return err
		}); err != nil {
			t.Fatalf("%s: preparar de novo: %v", tb.name, err)
		}
		var n int64
		if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) (err error) {
			n, err = r.Purge(ctx, tx)
			return err
		}); err != nil {
			t.Fatalf("%s: %v", r.Name, err)
		}
		if n < 1 {
			t.Fatalf("%s: nada apagado", r.Name)
		}
		if exists(tb, p.old) || !exists(tb, p.recent) {
			t.Fatalf("%s: vencido ficou = %v, recente ficou = %v", tb.name, exists(tb, p.old), exists(tb, p.recent))
		}
	}
}
