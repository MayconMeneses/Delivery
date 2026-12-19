// Comando purge-positions apaga o trajeto dos entregadores com mais de 30 dias
// (decisão D-09, retenção LGPD). Usa o papel delivery_migrator; a política do banco só
// deixa apagar o que já venceu. Rodar uma vez por dia (agendador do sistema ou da hospedagem).
//
//	DELIVERY_MIGRATOR_DSN=... go run ./cmd/purge-positions
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/tracking"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "purge-positions:", err)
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
		byTenant, e = tracking.PurgeExpired(ctx, tx)
		return e
	}); err != nil {
		return err
	}
	var total int64
	for tenant, n := range byTenant {
		total += n
		fmt.Printf("purge-positions: tenant %s: %d ponto(s) apagado(s)\n", tenant, n)
	}
	fmt.Printf("purge-positions: total %d (prazo %d dias)\n", total, tracking.RetentionDays)
	return nil
}
