// Comando cleanup faz as limpezas com prazo decidido (LGPD, minimização): pontos da porta pendentes ou
// recusados e trajeto dos entregadores. Usa o papel delivery_migrator; as políticas do banco só deixam
// apagar o que já venceu.
//
//	DELIVERY_MIGRATOR_DSN=... go run ./cmd/cleanup   uma vez, agora
//	delivery-cleanup daemon                          ao subir e depois a cada 24 h (serviço cleanup em produção)
//	delivery-cleanup healthcheck                     saudável = última limpeza completa há menos de 26 h
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/observations"
	"github.com/delivery/backend/internal/tracking"
)

const (
	interval   = 24 * time.Hour
	retryAfter = 10 * time.Minute
	maxAge     = 26 * time.Hour
	runTimeout = 5 * time.Minute
)

type task struct {
	name string
	days int
	run  func(context.Context, pgx.Tx) (map[string]int64, error)
}

var tasks = []task{
	{"pontos da porta", observations.RetentionDays, observations.PurgeExpired},
	{"trajeto", tracking.RetentionDays, tracking.PurgeExpired},
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatalf("cleanup: %v", err)
	}
}

func run(ctx context.Context, args []string) error {
	mode := "once"
	if len(args) == 1 {
		mode = args[0]
	} else if len(args) > 1 {
		return errors.New("use no máximo um argumento: daemon ou healthcheck")
	}
	stamp := filepath.Join(os.TempDir(), "cleanup-ok")
	if mode == "healthcheck" {
		return healthy(stamp, time.Now())
	}
	dsn := os.Getenv("DELIVERY_MIGRATOR_DSN")
	if dsn == "" {
		return errors.New("defina DELIVERY_MIGRATOR_DSN")
	}
	clean := func(ctx context.Context) error { return cleanAll(ctx, dsn, tasks) }
	switch mode {
	case "once":
		return clean(ctx)
	case "daemon":
		daemon(ctx, stamp, clean, sleep)
		return nil
	default:
		return fmt.Errorf("argumento desconhecido: %q (use daemon ou healthcheck)", mode)
	}
}

// daemon limpa já e depois uma vez por dia, até ctx acabar. Falha não encerra: tenta de novo em 10 min,
// e a verificação de saúde acusa se nenhuma limpeza completa der certo em 26 h.
func daemon(ctx context.Context, stamp string, clean func(context.Context) error, wait func(context.Context, time.Duration)) {
	for ctx.Err() == nil {
		next := interval
		err := clean(ctx)
		if err == nil {
			err = os.WriteFile(stamp, nil, 0o600)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			next = retryAfter
			log.Printf("limpeza falhou; nova tentativa em %s: %v", next, err)
		}
		wait(ctx, next)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// cleanAll roda cada limpeza na própria transação: a falha de uma não impede nem desfaz a outra.
func cleanAll(ctx context.Context, dsn string, tasks []task) error {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	var errs []error
	for _, t := range tasks {
		var byTenant map[string]int64
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			var e error
			byTenant, e = t.run(ctx, tx)
			return e
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.name, err))
			continue
		}
		var total int64
		for tenant, n := range byTenant {
			total += n
			log.Printf("%s: tenant %s: %d apagado(s)", t.name, tenant, n)
		}
		log.Printf("%s: total %d (prazo %d dias)", t.name, total, t.days)
	}
	return errors.Join(errs...)
}

func healthy(stamp string, now time.Time) error {
	info, err := os.Stat(stamp)
	if err != nil {
		return errors.New("nenhuma limpeza completa desde que o serviço subiu")
	}
	if age := now.Sub(info.ModTime()); age >= maxAge {
		return fmt.Errorf("última limpeza completa há %s", age.Round(time.Minute))
	}
	return nil
}
