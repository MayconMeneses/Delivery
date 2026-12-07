package scenarios

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/observations"
	"github.com/delivery/backend/internal/platform/db"
)

// migratorConn abre uma conexão do papel delivery_migrator (o papel do comando purge-observations).
func migratorConn(t *testing.T) *pgx.Conn {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, env("DELIVERY_MIGRATOR_DSN", "postgres://delivery_migrator:dev_migrator_pw@localhost:5433/delivery_test?sslmode=disable"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(ctx) })
	return conn
}

// age envelhece um ponto (só para o teste), no contexto do tenant dele.
func age(t *testing.T, conn *pgx.Conn, tenantID, obsID, interval string) {
	t.Helper()
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE app.address_observations SET observed_at = now() - $2::interval WHERE id = $1`, obsID, interval)
		if err == nil && tag.RowsAffected() != 1 {
			t.Fatalf("envelhecer ponto %s: %d linhas", obsID, tag.RowsAffected())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func observationExists(t *testing.T, f fixture, id string) bool {
	t.Helper()
	var n int
	err := db.InTenant(context.Background(), appPool, f.dispatcher, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM app.address_observations WHERE id = $1`, id).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func purge(t *testing.T, conn *pgx.Conn) map[string]int64 {
	t.Helper()
	ctx := context.Background()
	var out map[string]int64
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var e error
		out, e = observations.PurgeExpired(ctx, tx)
		return e
	}); err != nil {
		t.Fatalf("purge: %v", err)
	}
	return out
}

func TestObservationRetentionPurge(t *testing.T) {
	ctx := context.Background()
	door := observations.Input{Lat: -23.55061, Lng: -46.63342, AccuracyM: 8}
	newPoint := func(label string) (fixture, observations.Observation) {
		f := newFixture(t, label)
		d := inTransit(t, f)
		o, err := record(f, f.courierUA, d.ID, door)
		if err != nil {
			t.Fatalf("%s: registrar ponto: %v", label, err)
		}
		return f, o
	}
	review := func(f fixture, o observations.Observation, decision string) {
		if err := db.InTenant(ctx, appPool, f.dispatcher, func(tx pgx.Tx) error {
			_, err := observations.Review(ctx, tx, f.ownerID, o.ID, observations.ReviewInput{Decision: decision, ExpectedVersion: o.Version})
			return err
		}); err != nil {
			t.Fatalf("revisar (%s): %v", decision, err)
		}
	}

	oldPending, pOld := newPoint("ret-pendente-antigo")
	oldRejected, rOld := newPoint("ret-recusado-antigo")
	review(oldRejected, rOld, "reject")
	oldAccepted, aOld := newPoint("ret-aceito-antigo")
	review(oldAccepted, aOld, "accept")
	recent, pNew := newPoint("ret-pendente-recente")
	edge, pEdge := newPoint("ret-pendente-179d")

	conn := migratorConn(t)
	age(t, conn, oldPending.tenantID, pOld.ID, "200 days")
	age(t, conn, oldRejected.tenantID, rOld.ID, "181 days")
	age(t, conn, oldAccepted.tenantID, aOld.ID, "400 days")
	age(t, conn, edge.tenantID, pEdge.ID, "179 days")

	// A aplicação não apaga pontos, nem do próprio tenant.
	err := db.InTenant(ctx, appPool, oldPending.dispatcher, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM app.address_observations WHERE id = $1`, pOld.ID)
		return err
	})
	if err == nil {
		t.Fatal("delivery_app conseguiu apagar ponto observado")
	}

	// Sem a marca de limpeza, o migrator também não apaga nada (a política exige a marca).
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM app.address_observations WHERE id = $1`, pOld.ID)
		if err == nil && tag.RowsAffected() != 0 {
			t.Fatalf("delete sem a marca de limpeza apagou %d linha(s)", tag.RowsAffected())
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

	got := purge(t, conn)
	for _, c := range []struct {
		name string
		f    fixture
		id   string
		gone bool
	}{
		{"pendente com 200 dias", oldPending, pOld.ID, true},
		{"recusado com 181 dias", oldRejected, rOld.ID, true},
		{"aceito com 400 dias", oldAccepted, aOld.ID, false},
		{"pendente recente", recent, pNew.ID, false},
		{"pendente com 179 dias", edge, pEdge.ID, false},
	} {
		if exists := observationExists(t, c.f, c.id); exists == c.gone {
			t.Errorf("%s: existe=%v, esperado apagado=%v", c.name, exists, c.gone)
		}
		want := int64(0)
		if c.gone {
			want = 1
		}
		if got[c.f.tenantID] != want {
			t.Errorf("%s: contagem do tenant = %d, esperado %d", c.name, got[c.f.tenantID], want)
		}
	}

	// O endereço aceito continua com a localização vinda do ponto.
	var precision string
	if err := db.InTenant(ctx, appPool, oldAccepted.dispatcher, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT precision FROM app.customer_addresses WHERE id = $1`, oldAccepted.address.ID).Scan(&precision)
	}); err != nil || precision != "point" {
		t.Fatalf("endereço aceito perdeu a localização: %q %v", precision, err)
	}

	// Rodar de novo não apaga nada destes tenants.
	again := purge(t, conn)
	for _, f := range []fixture{oldPending, oldRejected, oldAccepted, recent, edge} {
		if again[f.tenantID] != 0 {
			t.Errorf("segunda execução apagou %d ponto(s) do tenant %s", again[f.tenantID], f.tenantID)
		}
	}
}
