// Testes de integração dos cenários críticos do M1 (seção 24 da diretriz).
// Rodam com o PAPEL DA APLICAÇÃO (delivery_app), nunca com superusuário.
// Precisam do banco de deploy/docker-compose.yml. Sem banco, a execução FALHA
// (para NOT_RUN nunca parecer aprovação). Para pular conscientemente: DELIVERY_SKIP_DB=1.
package scenarios

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/internal/couriers"
	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/db"
	"github.com/delivery/backend/internal/platform/ids"
	"github.com/delivery/backend/internal/tenancy"
)

var appPool *pgxpool.Pool

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	migrator := env("DELIVERY_MIGRATOR_DSN", "postgres://delivery_migrator:dev_migrator_pw@localhost:5433/delivery_test?sslmode=disable")
	app := env("DELIVERY_APP_DSN", "postgres://delivery_app:dev_app_pw@localhost:5433/delivery_test?sslmode=disable")

	unavailable := func(err error) {
		cancel()
		if os.Getenv("DELIVERY_SKIP_DB") == "1" {
			fmt.Fprintf(os.Stderr, "NOT_RUN: DELIVERY_SKIP_DB=1, cenários de integração pulados: %v\n", err)
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "FAIL: banco indisponível (suba deploy/docker-compose.yml ou use DELIVERY_SKIP_DB=1): %v\n", err)
		os.Exit(1)
	}
	if err := db.Migrate(ctx, migrator); err != nil {
		unavailable(err)
	}
	pool, err := pgxpool.New(ctx, app)
	if err != nil {
		unavailable(err)
	}
	if err := pool.Ping(ctx); err != nil {
		unavailable(err)
	}
	appPool = pool
	cancel()
	code := m.Run()
	pool.Close()
	os.Exit(code)
}

// fixture é um tenant isolado com dados mínimos, criado só para o teste.
type fixture struct {
	tenantID      string
	ownerID       string
	dispatcher    db.Scope
	customer      customers.Customer
	address       customers.Address
	order         orders.Order
	courierA      couriers.Courier // vinculado ao usuário courierUserA
	courierB      couriers.Courier
	courierUA     string
	courierUB     string
	ownerEmail    string
	courierEmailA string
}

func (f fixture) asUser(uid string) db.Scope { return db.Scope{TenantID: f.tenantID, UserID: uid} }

func newFixture(t *testing.T, label string) fixture {
	t.Helper()
	ctx := context.Background()
	suffix := ids.New()[:8]
	p, err := tenancy.Provision(ctx, appPool, "Teste "+label+" "+suffix, tenancy.NewUser{
		Email: "owner-" + suffix + "@teste.invalid", Name: "Dono " + label, Password: "senha-ficticia-123",
	})
	if err != nil {
		t.Fatalf("provisionar tenant: %v", err)
	}
	f := fixture{tenantID: p.TenantID, ownerID: p.OwnerID, ownerEmail: "owner-" + suffix + "@teste.invalid"}
	f.dispatcher = f.asUser(p.OwnerID)

	lat, lng := -23.55052, -46.63331
	err = db.InTenant(ctx, appPool, f.dispatcher, func(tx pgx.Tx) error {
		for i, dst := range []*string{&f.courierUA, &f.courierUB} {
			uid, err := tenancy.CreateUser(ctx, tx, tenancy.NewUser{
				Email: fmt.Sprintf("courier%d-%s@teste.invalid", i, suffix), Name: "Entregador", Password: "senha-ficticia-123",
			})
			if err != nil {
				return err
			}
			if err := tenancy.AddMember(ctx, tx, f.ownerID, uid, "courier"); err != nil {
				return err
			}
			*dst = uid
			if i == 0 {
				f.courierEmailA = fmt.Sprintf("courier%d-%s@teste.invalid", i, suffix)
			}
		}
		var err error
		if f.customer, err = customers.Create(ctx, tx, f.ownerID, customers.CreateInput{Name: "Cliente " + label, Phone: "11999990000"}); err != nil {
			return err
		}
		if f.address, err = customers.AddAddress(ctx, tx, f.ownerID, f.customer.ID, customers.AddressInput{
			Street: "Rua Fictícia", Number: "100", City: "São Paulo", State: "SP", Reference: "portão azul",
			Lat: &lat, Lng: &lng, LocationConfirmed: true,
		}); err != nil {
			return err
		}
		if f.order, err = orders.Create(ctx, tx, f.ownerID, orders.CreateInput{
			CustomerID: f.customer.ID, AddressID: f.address.ID, DeliveryFeeCents: 700, PaymentMethod: "pix",
			Items: []orders.Item{{Description: "Marmita", Quantity: 2, UnitPriceCents: 2590}},
		}); err != nil {
			return err
		}
		for _, c := range []struct {
			dst *couriers.Courier
			uid string
		}{{&f.courierA, f.courierUA}, {&f.courierB, f.courierUB}} {
			cr, err := couriers.Create(ctx, tx, f.ownerID, couriers.CreateInput{UserID: c.uid, Name: "Entregador"})
			if err != nil {
				return err
			}
			if *c.dst, err = couriers.SetStatus(ctx, tx, f.ownerID, cr.ID, "available"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("montar fixture: %v", err)
	}
	return f
}

// in executa fn numa transação do escopo e falha o teste se a infraestrutura falhar.
func in(t *testing.T, s db.Scope, fn func(ctx context.Context, tx pgx.Tx) error) error {
	t.Helper()
	ctx := context.Background()
	return db.InTenant(ctx, appPool, s, func(tx pgx.Tx) error { return fn(ctx, tx) })
}
