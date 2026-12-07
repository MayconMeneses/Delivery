// Comando seed-lai carrega uma base de endereços FICTÍCIA para desenvolvimento local.
// Nenhum dado real (nem OpenStreetMap, nem fornecedor): licença e fonte reais dependem
// da decisão D-03. Usa o papel delivery_migrator, o único que pode carregar a base global.
//
//	DELIVERY_MIGRATOR_DSN=... go run ./cmd/seed-lai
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

const cityName = "Cidade Demonstração"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed-lai:", err)
		os.Exit(1)
	}
}

func pt(lat, lng float64) (*float64, *float64) { return &lat, &lng }

func run() error {
	ctx := context.Background()
	dsn := os.Getenv("DELIVERY_MIGRATOR_DSN")
	if dsn == "" {
		return errors.New("defina DELIVERY_MIGRATOR_DSN")
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)

	o := lai.Origin{Source: "fictitious_seed", Ref: "cmd/seed-lai", License: "dados fictícios para desenvolvimento"}
	created := false
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app.lai_localities
			WHERE kind = 'city' AND name = $1 AND source = 'fictitious_seed')`, cityName).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		if err := lai.BeginLoad(ctx, tx); err != nil {
			return err
		}
		la, ln := pt(-23.5600, -46.6550)
		city, err := lai.InsertLocality(ctx, tx, o, "city", cityName, "", "SP", la, ln)
		if err != nil {
			return err
		}
		la, ln = pt(-23.5580, -46.6520)
		centro, err := lai.InsertLocality(ctx, tx, o, "district", "Centro", city, "", la, ln)
		if err != nil {
			return err
		}
		la, ln = pt(-23.5650, -46.6600)
		jardim, err := lai.InsertLocality(ctx, tx, o, "district", "Jardim das Acácias", city, "", la, ln)
		if err != nil {
			return err
		}
		la, ln = pt(-23.6100, -46.7000)
		sitio, err := lai.InsertLocality(ctx, tx, o, "rural_locality", "Sítio Boa Esperança", city, "", la, ln)
		if err != nil {
			return err
		}
		if err := lai.InsertAlias(ctx, tx, o, "", sitio, "Sítio do Zé Bento", "popular"); err != nil {
			return err
		}
		streets := []struct {
			name, district, cep string
			lat, lng            float64
		}{
			{"Rua Exemplo", centro, "00001-000", -23.5614, -46.6559},
			{"Avenida Doutor Antônio Fictício", centro, "00002-000", -23.5590, -46.6530},
			{"Rua das Flores", jardim, "00003-000", -23.5660, -46.6610},
			{"Travessa São João", jardim, "", -23.5670, -46.6595},
			{"Estrada do Sítio", "", "", -23.6050, -46.6950},
		}
		ids := map[string]string{}
		for _, s := range streets {
			la, ln := pt(s.lat, s.lng)
			id, err := lai.InsertStreet(ctx, tx, o, city, s.district, s.name, s.cep, la, ln)
			if err != nil {
				return err
			}
			ids[s.name] = id
		}
		if err := lai.InsertAlias(ctx, tx, o, ids["Avenida Doutor Antônio Fictício"], "", "Avenida do Mercado", "popular"); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return err
	}
	if created {
		fmt.Println("seed-lai: base fictícia carregada (" + cityName + ")")
	} else {
		fmt.Println("seed-lai: já existe, nada a fazer")
	}
	return nil
}
