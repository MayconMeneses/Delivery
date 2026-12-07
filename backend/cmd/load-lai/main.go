// Comando load-lai carrega na base global os dados OFICIAIS versionados em
// internal/lai/data (hoje: município e distritos do IBGE). Usa o papel delivery_migrator.
//
//	DELIVERY_MIGRATOR_DSN=... go run ./cmd/load-lai
//
// Rodar de novo não duplica nada.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/lai"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "load-lai:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	dsn := os.Getenv("DELIVERY_MIGRATOR_DSN")
	if dsn == "" {
		return errors.New("defina DELIVERY_MIGRATOR_DSN")
	}
	ms, err := lai.OfficialMunicipalities()
	if err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	for _, m := range ms {
		var created bool
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if err := lai.BeginLoad(ctx, tx); err != nil {
				return err
			}
			var e error
			created, e = lai.LoadIBGE(ctx, tx, m)
			return e
		})
		if err != nil {
			return fmt.Errorf("%s: %w", m.Municipality.Name, err)
		}
		if created {
			fmt.Printf("load-lai: %s-%s carregado (%d distritos)\n", m.Municipality.Name, m.State, len(m.Districts))
		} else {
			fmt.Printf("load-lai: %s-%s já existe, nada a fazer\n", m.Municipality.Name, m.State)
		}
	}
	return nil
}
