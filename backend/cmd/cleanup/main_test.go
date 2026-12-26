package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestDaemonRetriesSoonAfterFailureAndDailyAfterSuccess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stamp := filepath.Join(t.TempDir(), "ok")
	results := []error{errors.New("banco fora do ar"), nil, errors.New("banco fora do ar")}
	runs := 0
	clean := func(context.Context) error { runs++; return results[runs-1] }
	var waits []time.Duration
	daemon(ctx, stamp, clean, func(_ context.Context, d time.Duration) {
		waits = append(waits, d)
		_, err := os.Stat(stamp)
		if done := err == nil; done != (runs >= 2) {
			t.Fatalf("depois da limpeza %d: marca de sucesso = %v", runs, done)
		}
		if runs == len(results) {
			cancel()
		}
	})
	if len(waits) != 3 || waits[0] != retryAfter || waits[1] != interval || waits[2] != retryAfter {
		t.Fatalf("esperas: %v", waits)
	}
}

func TestSleepStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	sleep(ctx, time.Hour)
	if time.Since(start) > 5*time.Second {
		t.Fatal("a espera não parou com o encerramento do serviço")
	}
}

func TestHealthy(t *testing.T) {
	stamp := filepath.Join(t.TempDir(), "ok")
	now := time.Now()
	if healthy(stamp, now) == nil {
		t.Fatal("saudável sem nenhuma limpeza")
	}
	if err := os.WriteFile(stamp, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := healthy(stamp, now.Add(25*time.Hour)); err != nil {
		t.Fatalf("25 h depois: %v", err)
	}
	if healthy(stamp, now.Add(27*time.Hour)) == nil {
		t.Fatal("saudável 27 h depois da última limpeza")
	}
}

func TestRunRefusesBadArguments(t *testing.T) {
	t.Setenv("DELIVERY_MIGRATOR_DSN", "")
	if run(context.Background(), nil) == nil {
		t.Fatal("rodou sem DELIVERY_MIGRATOR_DSN")
	}
	t.Setenv("DELIVERY_MIGRATOR_DSN", "postgres://ninguem@127.0.0.1:1/nada")
	for _, args := range [][]string{{"tudo"}, {"daemon", "extra"}} {
		if run(context.Background(), args) == nil {
			t.Fatalf("aceitou %v", args)
		}
	}
}

// Com o banco: a falha de uma limpeza é relatada e não impede a seguinte.
func TestOneFailureDoesNotStopTheOther(t *testing.T) {
	dsn := os.Getenv("DELIVERY_MIGRATOR_DSN")
	if dsn == "" {
		if os.Getenv("DELIVERY_REQUIRE_DB") == "1" {
			dsn = "postgres://delivery_migrator:dev_migrator_pw@localhost:5433/delivery_test?sslmode=disable"
		} else {
			t.Skip("sem banco de teste")
		}
	}
	broken := errors.New("quebrou")
	ran := false
	err := cleanAll(context.Background(), dsn, []task{
		{"primeira", 1, func(ctx context.Context, tx pgx.Tx) (map[string]int64, error) {
			_, _ = tx.Exec(ctx, "SELECT 1/0") // transação abortada, como numa falha real
			return nil, broken
		}},
		{"segunda", 1, func(ctx context.Context, tx pgx.Tx) (map[string]int64, error) {
			_, err := tx.Exec(ctx, "SELECT 1")
			ran = err == nil
			return nil, err
		}},
	})
	if !errors.Is(err, broken) || !ran {
		t.Fatalf("erro = %v, segunda rodou = %v", err, ran)
	}
}
