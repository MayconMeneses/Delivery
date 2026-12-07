// Comando purge-observations apaga pontos da porta pendentes ou recusados com
// mais de 180 dias (retenção LGPD). Usa o papel delivery_migrator. Rodar uma vez
// por dia (agendador do sistema ou do provedor de hospedagem).
//
//	DELIVERY_MIGRATOR_DSN=... go run ./cmd/purge-observations
//
// Rodar de novo no mesmo dia não apaga nada além do que já venceu.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/observations"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "purge-observations:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	dsn := os.Getenv("DELIVERY_MIGRATOR_DSN")
	if dsn == "" {
		return errors.New("defina DELIVERY_MIGRATOR_DSN")
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	var byTenant map[string]int64
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var e error
		byTenant, e = observations.PurgeExpired(ctx, tx)
		return e
	}); err != nil {
		return err
	}
	var total int64
	for tenant, n := range byTenant {
		total += n
		fmt.Printf("purge-observations: tenant %s: %d ponto(s) apagado(s)\n", tenant, n)
	}
	fmt.Printf("purge-observations: total %d (prazo %d dias)\n", total, observations.RetentionDays)
	return nil
}
