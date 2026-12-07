// Comando seed cria um estabelecimento de demonstração para desenvolvimento local.
// Dados fictícios. A senha vem de DELIVERY_SEED_PASSWORD (mínimo 10 caracteres) e não é impressa.
//
//	DELIVERY_APP_DSN=... DELIVERY_SEED_PASSWORD=... go run ./cmd/seed
//
// Usuários criados: dono@demo.invalid (proprietário) e entregador@demo.invalid (entregador).
// Rodar de novo não duplica nada.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/internal/couriers"
	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/platform/db"
	"github.com/delivery/backend/internal/tenancy"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	dsn, pw := os.Getenv("DELIVERY_APP_DSN"), os.Getenv("DELIVERY_SEED_PASSWORD")
	if dsn == "" || len(pw) < 10 {
		return errors.New("defina DELIVERY_APP_DSN e DELIVERY_SEED_PASSWORD (mínimo 10 caracteres)")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()

	p, err := tenancy.Provision(ctx, pool, "Restaurante Demonstração", tenancy.NewUser{
		Email: "dono@demo.invalid", Name: "Dono Demonstração", Password: pw,
	})
	if errors.Is(err, apperr.ErrConflict) {
		fmt.Println("seed: já existe, nada a fazer")
		return nil
	}
	if err != nil {
		return err
	}
	lat, lng := -23.561414, -46.655881
	err = db.InTenant(ctx, pool, db.Scope{TenantID: p.TenantID, UserID: p.OwnerID}, func(tx pgx.Tx) error {
		uid, err := tenancy.CreateUser(ctx, tx, tenancy.NewUser{Email: "entregador@demo.invalid", Name: "Entregador Demonstração", Password: pw})
		if err != nil {
			return err
		}
		if err := tenancy.AddMember(ctx, tx, p.OwnerID, uid, "courier"); err != nil {
			return err
		}
		c, err := couriers.Create(ctx, tx, p.OwnerID, couriers.CreateInput{UserID: uid, Name: "Entregador Demonstração", Phone: "11900000000"})
		if err != nil {
			return err
		}
		if _, err := couriers.SetStatus(ctx, tx, p.OwnerID, c.ID, "available"); err != nil {
			return err
		}
		cust, err := customers.Create(ctx, tx, p.OwnerID, customers.CreateInput{Name: "Cliente Exemplo", Phone: "11911112222"})
		if err != nil {
			return err
		}
		_, err = customers.AddAddress(ctx, tx, p.OwnerID, cust.ID, customers.AddressInput{
			Label: "Casa", Street: "Rua Exemplo", Number: "123", District: "Centro", City: "São Paulo", State: "SP",
			Reference: "portão verde", Lat: &lat, Lng: &lng, LocationConfirmed: true,
		})
		return err
	})
	if err != nil {
		return err
	}
	fmt.Println("seed: estabelecimento de demonstração criado (dono@demo.invalid, entregador@demo.invalid)")
	return nil
}
