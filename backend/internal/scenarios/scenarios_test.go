package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/couriers"
	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/idempotency"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/apperr"
)

// O papel da aplicação não pode ser superusuário nem ignorar RLS, e todas as
// tabelas privadas precisam de RLS habilitado e forçado.
func TestAppRoleAndRLSConfiguration(t *testing.T) {
	ctx := context.Background()
	var super, bypass bool
	if err := appPool.QueryRow(ctx, `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&super, &bypass); err != nil {
		t.Fatal(err)
	}
	if super || bypass {
		t.Fatalf("papel da aplicação com privilégio indevido: super=%v bypassrls=%v", super, bypass)
	}
	rows, err := appPool.Query(ctx, `
		SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity, pg_get_userbyid(c.relowner)
		  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = 'app' AND c.relkind = 'r' AND c.relname <> 'goose_db_version'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var name, owner string
		var rls, force bool
		if err := rows.Scan(&name, &rls, &force, &owner); err != nil {
			t.Fatal(err)
		}
		n++
		if !rls || !force {
			t.Errorf("tabela %s sem RLS forçado (rls=%v force=%v)", name, rls, force)
		}
		if owner == "delivery_app" {
			t.Errorf("tabela %s pertence ao papel da aplicação", name)
		}
	}
	if n < 12 {
		t.Fatalf("esperava ao menos 12 tabelas no schema app, achei %d", n)
	}
}

// Cenário crítico 1: um tenant tenta consultar, relacionar ou alterar dados de outro.
func TestCrossTenantIsolation(t *testing.T) {
	a := newFixture(t, "A")
	b := newFixture(t, "B")

	t.Run("leitura direta por ID devolve não encontrado", func(t *testing.T) {
		err := in(t, b.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			_, err := customers.Get(ctx, tx, a.customer.ID)
			return err
		})
		if !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("esperava ErrNotFound, veio %v", err)
		}
		err = in(t, b.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			_, err := orders.Get(ctx, tx, a.order.ID)
			return err
		})
		if !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("pedido de A visível para B: %v", err)
		}
	})

	t.Run("busca e contagens não incluem dados de outro tenant", func(t *testing.T) {
		err := in(t, b.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			list, err := customers.Search(ctx, tx, "Cliente", 100)
			if err != nil {
				return err
			}
			for _, c := range list {
				if c.ID == a.customer.ID {
					t.Errorf("busca de B retornou cliente de A")
				}
			}
			for _, table := range []string{"customers", "orders", "deliveries", "couriers", "audit_log", "memberships"} {
				var n int
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM app.`+table+` WHERE tenant_id = $1`, a.tenantID).Scan(&n); err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("B enxerga %d linhas de A em %s", n, table)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("B não cria pedido com cliente e endereço de A", func(t *testing.T) {
		err := in(t, b.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			_, err := orders.Create(ctx, tx, b.ownerID, orders.CreateInput{
				CustomerID: a.customer.ID, AddressID: a.address.ID, PaymentMethod: "cash",
				Items: []orders.Item{{Description: "x", Quantity: 1, UnitPriceCents: 100}},
			})
			return err
		})
		if !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("esperava ErrNotFound, veio %v", err)
		}
	})

	t.Run("B não atribui entrega de A nem usa entregador de A", func(t *testing.T) {
		err := in(t, b.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			_, err := deliveries.Assign(ctx, tx, b.ownerID, a.order.DeliveryID, b.courierA.ID, 1)
			return err
		})
		if !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("entrega de A atribuível por B: %v", err)
		}
		err = in(t, b.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			_, err := deliveries.Assign(ctx, tx, b.ownerID, b.order.DeliveryID, a.courierA.ID, 1)
			return err
		})
		if !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("entregador de A usado por B: %v", err)
		}
	})

	t.Run("SQL direto com tenant_id de A é bloqueado pelo RLS", func(t *testing.T) {
		err := in(t, b.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO app.customers (tenant_id, name) VALUES ($1, 'intruso')`, a.tenantID)
			return apperr.FromDB(err)
		})
		if !errors.Is(err, apperr.ErrForbidden) {
			t.Fatalf("esperava bloqueio do RLS, veio %v", err)
		}
		err = in(t, b.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE app.customers SET name = 'alterado' WHERE id = $1`, a.customer.ID)
			if err == nil && tag.RowsAffected() != 0 {
				t.Errorf("B alterou %d clientes de A", tag.RowsAffected())
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("sem contexto de tenant nada é visível", func(t *testing.T) {
		var n int
		if err := appPool.QueryRow(context.Background(), `SELECT count(*) FROM app.customers`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("sem contexto, %d clientes visíveis", n)
		}
	})
}

// Cenário crítico 2: dois despachantes atribuem a mesma entrega ao mesmo tempo.
func TestConcurrentAssignment(t *testing.T) {
	for round := 0; round < 5; round++ {
		f := newFixture(t, "concorrencia")
		var wg sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		for i, courierID := range []string{f.courierA.ID, f.courierB.ID} {
			wg.Add(1)
			go func(i int, courierID string) {
				defer wg.Done()
				<-start
				errs[i] = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
					_, err := deliveries.Assign(ctx, tx, f.ownerID, f.order.DeliveryID, courierID, 1)
					return err
				})
			}(i, courierID)
		}
		close(start)
		wg.Wait()

		ok, conflict := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case errors.Is(err, apperr.ErrConflict):
				conflict++
			default:
				t.Fatalf("erro inesperado: %v", err)
			}
		}
		if ok != 1 || conflict != 1 {
			t.Fatalf("rodada %d: esperava 1 sucesso e 1 conflito, veio ok=%d conflito=%d", round, ok, conflict)
		}
		var active int
		_ = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM app.delivery_assignments WHERE delivery_id = $1 AND ended_at IS NULL`,
				f.order.DeliveryID).Scan(&active)
		})
		if active != 1 {
			t.Fatalf("rodada %d: %d atribuições ativas", round, active)
		}
	}
}

// Cenário crítico 6: reenvio do mesmo comando não repete o efeito.
func TestIdempotentAssignment(t *testing.T) {
	f := newFixture(t, "idempotencia")
	key := "assign-" + f.order.DeliveryID
	assign := func(courierID string) ([]byte, bool, error) {
		var body []byte
		var replay bool
		err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			req := map[string]any{"delivery_id": f.order.DeliveryID, "courier_id": courierID, "expected_version": 1}
			var err error
			body, replay, err = idempotency.Run(ctx, tx, f.ownerID, key, "delivery.assign", req, func() (any, error) {
				return deliveries.Assign(ctx, tx, f.ownerID, f.order.DeliveryID, courierID, 1)
			})
			return err
		})
		return body, replay, err
	}

	first, replay1, err := assign(f.courierA.ID)
	if err != nil || replay1 {
		t.Fatalf("primeiro envio: replay=%v err=%v", replay1, err)
	}
	second, replay2, err := assign(f.courierA.ID)
	if err != nil || !replay2 {
		t.Fatalf("reenvio: esperava replay sem erro, veio replay=%v err=%v", replay2, err)
	}
	if string(first) != string(second) {
		t.Fatalf("reenvio devolveu resposta diferente")
	}
	var d deliveries.Delivery
	if err := json.Unmarshal(second, &d); err != nil || d.Version != 2 {
		t.Fatalf("resposta gravada inválida: %s (%v)", second, err)
	}

	_, _, err = assign(f.courierB.ID)
	if !errors.Is(err, apperr.ErrIdempotencyMismatch) {
		t.Fatalf("mesma chave com outro conteúdo: esperava mismatch, veio %v", err)
	}

	_ = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		cur, err := deliveries.Get(ctx, tx, f.order.DeliveryID)
		if err != nil {
			return err
		}
		if cur.Version != 2 || cur.CourierID != f.courierA.ID {
			t.Errorf("efeito repetido ou alterado: versão %d, entregador %s", cur.Version, cur.CourierID)
		}
		var n int
		_ = tx.QueryRow(ctx, `SELECT count(*) FROM app.delivery_assignments WHERE delivery_id = $1`, f.order.DeliveryID).Scan(&n)
		if n != 1 {
			t.Errorf("esperava 1 atribuição no histórico, há %d", n)
		}
		return nil
	})
}

// Cenário crítico 7: o endereço cadastral muda com a entrega em andamento.
func TestAddressChangeKeepsOrderSnapshot(t *testing.T) {
	f := newFixture(t, "endereco")
	newLat, newLng := -22.9, -43.2
	err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		_, err := customers.UpdateAddress(ctx, tx, f.ownerID, f.address.ID, f.address.Version, customers.AddressInput{
			Street: "Avenida Nova", Number: "999", City: "Rio de Janeiro", State: "RJ",
			Lat: &newLat, Lng: &newLng, LocationConfirmed: true,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		o, err := orders.Get(ctx, tx, f.order.ID)
		if err != nil {
			return err
		}
		if o.Address.Street != "Rua Fictícia" || o.Address.City != "São Paulo" || o.Address.Reference != "portão azul" {
			t.Errorf("snapshot do pedido mudou: %+v", o.Address)
		}
		if o.Address.Lat == nil || *o.Address.Lat != -23.55052 {
			t.Errorf("coordenada do pedido mudou: %v", o.Address.Lat)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Atualização com versão antiga é recusada (edição concorrente).
	err = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		_, err := customers.UpdateAddress(ctx, tx, f.ownerID, f.address.ID, f.address.Version, customers.AddressInput{Street: "X", City: "Y"})
		return err
	})
	if !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("esperava conflito de versão, veio %v", err)
	}
}

// Fluxo piloto completo e regras de estado (invariantes 3, 5 e 6).
func TestPilotFlowAndStateRules(t *testing.T) {
	f := newFixture(t, "fluxo")
	ctx := context.Background()
	_ = ctx
	var d deliveries.Delivery
	mustOK := func(step string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	mustOK("atribuir", in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		d, err = deliveries.Assign(ctx, tx, f.ownerID, f.order.DeliveryID, f.courierA.ID, 1)
		return err
	}))

	// Coleta antes do pedido ficar pronto é recusada (invariante 3).
	err := in(t, f.asUser(f.courierUA), func(ctx context.Context, tx pgx.Tx) error {
		_, err := deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version)
		return err
	})
	if !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("coleta com pedido não pronto: esperava conflito, veio %v", err)
	}

	mustOK("pedido pronto", in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		_, err := orders.Advance(ctx, tx, f.ownerID, f.order.ID, orders.StatusReady, f.order.Version)
		return err
	}))

	// Outro entregador não executa passos de entrega alheia.
	err = in(t, f.asUser(f.courierUB), func(ctx context.Context, tx pgx.Tx) error {
		_, err := deliveries.PickUp(ctx, tx, f.courierUB, d.ID, d.Version)
		return err
	})
	if !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("entregador não atribuído: esperava ErrForbidden, veio %v", err)
	}

	mustOK("coletar", in(t, f.asUser(f.courierUA), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		d, err = deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version)
		return err
	}))

	// Depois da coleta: sem reatribuição automática (invariante 5) e sem cancelamento simples.
	err = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		_, err := deliveries.Assign(ctx, tx, f.ownerID, d.ID, f.courierB.ID, d.Version)
		return err
	})
	if !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("reatribuição após coleta: esperava conflito, veio %v", err)
	}
	err = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		o, err := orders.Get(ctx, tx, f.order.ID)
		if err != nil {
			return err
		}
		_, err = orders.Cancel(ctx, tx, f.ownerID, f.order.ID, "cliente desistiu", o.Version)
		return err
	})
	if !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("cancelamento após coleta: esperava conflito, veio %v", err)
	}

	mustOK("sair", in(t, f.asUser(f.courierUA), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		d, err = deliveries.Depart(ctx, tx, f.courierUA, d.ID, d.Version)
		return err
	}))
	mustOK("concluir", in(t, f.asUser(f.courierUA), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		d, err = deliveries.Complete(ctx, tx, f.courierUA, d.ID, d.Version)
		return err
	}))
	mustOK("conferir estado final e auditoria", in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		o, err := orders.Get(ctx, tx, f.order.ID)
		if err != nil {
			return err
		}
		if o.Status != orders.StatusDelivered || d.Status != deliveries.StatusDelivered {
			t.Errorf("estado final: pedido %s, entrega %s", o.Status, d.Status)
		}
		if o.TotalCents != 2*2590+700 {
			t.Errorf("total em centavos: %d", o.TotalCents)
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM app.audit_log WHERE entity_id = $1`, d.ID).Scan(&n); err != nil {
			return err
		}
		if n < 4 {
			t.Errorf("auditoria da entrega incompleta: %d registros", n)
		}
		return nil
	}))
	// A aplicação não consegue alterar nem apagar a auditoria (transação própria,
	// porque o erro esperado aborta a transação).
	for _, stmt := range []string{`UPDATE app.audit_log SET action = 'x'`, `DELETE FROM app.audit_log`} {
		err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, stmt)
			return apperr.FromDB(err)
		})
		if !errors.Is(err, apperr.ErrForbidden) {
			t.Errorf("%s: esperava permissão negada, veio %v", stmt, err)
		}
	}
}

// Cancelamento antes da coleta preserva histórico e impede conclusão posterior.
func TestCancelBeforePickupPreservesHistory(t *testing.T) {
	f := newFixture(t, "cancelamento")
	var d deliveries.Delivery
	err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if d, err = deliveries.Assign(ctx, tx, f.ownerID, f.order.DeliveryID, f.courierA.ID, 1); err != nil {
			return err
		}
		_, err = orders.Cancel(ctx, tx, f.ownerID, f.order.ID, "cliente desistiu", f.order.Version)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = in(t, f.asUser(f.courierUA), func(ctx context.Context, tx pgx.Tx) error {
		_, err := deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version+1)
		return err
	})
	if !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("coleta de entrega cancelada: esperava ErrConflict, veio %v", err)
	}
	err = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		var orderRows, items, assignments int
		var endReason string
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM app.orders WHERE id = $1 AND status = 'cancelled'`, f.order.ID).Scan(&orderRows); err != nil {
			return err
		}
		_ = tx.QueryRow(ctx, `SELECT count(*) FROM app.order_items WHERE order_id = $1`, f.order.ID).Scan(&items)
		_ = tx.QueryRow(ctx, `SELECT count(*), max(end_reason) FROM app.delivery_assignments WHERE delivery_id = $1`, d.ID).Scan(&assignments, &endReason)
		if orderRows != 1 || items != 1 || assignments != 1 || endReason != "cancelled" {
			t.Errorf("histórico perdido: pedido=%d itens=%d atribuições=%d motivo=%q", orderRows, items, assignments, endReason)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Corrida entre cancelamento (despachante) e coleta (entregador) do mesmo pedido pronto.
// Exatamente um vence; o outro recebe conflito; o estado final nunca fica misturado.
func TestConcurrentCancelVsPickup(t *testing.T) {
	for round := 0; round < 5; round++ {
		f := newFixture(t, "cancelxcoleta")
		var d deliveries.Delivery
		var o orders.Order
		err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			if d, err = deliveries.Assign(ctx, tx, f.ownerID, f.order.DeliveryID, f.courierA.ID, 1); err != nil {
				return err
			}
			o, err = orders.Advance(ctx, tx, f.ownerID, f.order.ID, orders.StatusReady, f.order.Version)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var cancelErr, pickErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			cancelErr = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
				_, err := orders.Cancel(ctx, tx, f.ownerID, f.order.ID, "corrida", o.Version)
				return err
			})
		}()
		go func() {
			defer wg.Done()
			<-start
			pickErr = in(t, f.asUser(f.courierUA), func(ctx context.Context, tx pgx.Tx) error {
				_, err := deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version)
				return err
			})
		}()
		close(start)
		wg.Wait()

		if (cancelErr == nil) == (pickErr == nil) {
			t.Fatalf("rodada %d: esperava exatamente um vencedor (cancel=%v, coleta=%v)", round, cancelErr, pickErr)
		}
		for _, e := range []error{cancelErr, pickErr} {
			if e != nil && !errors.Is(e, apperr.ErrConflict) {
				t.Fatalf("rodada %d: perdedor deveria receber ErrConflict, veio %v", round, e)
			}
		}
		_ = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			var os, ds string
			if err := tx.QueryRow(ctx, `SELECT o.status, d.status FROM app.orders o JOIN app.deliveries d ON d.order_id = o.id WHERE o.id = $1`,
				f.order.ID).Scan(&os, &ds); err != nil {
				return err
			}
			valid := (os == "cancelled" && ds == "cancelled") || (os == "out_for_delivery" && ds == "picked_up")
			if !valid {
				t.Errorf("rodada %d: estado misturado pedido=%s entrega=%s", round, os, ds)
			}
			return nil
		})
	}
}

// RQ-M1-07: a disponibilidade do entregador é revalidada no momento da atribuição.
func TestAssignRevalidatesCourierAvailability(t *testing.T) {
	f := newFixture(t, "disponibilidade")
	err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		_, err := couriers.SetStatus(ctx, tx, f.ownerID, f.courierA.ID, "offline")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		_, err := deliveries.Assign(ctx, tx, f.ownerID, f.order.DeliveryID, f.courierA.ID, 1)
		return err
	})
	if !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("entregador offline: esperava ErrConflict, veio %v", err)
	}
}

// Insucesso: em_trânsito -> falhou, pedido delivery_failed, atribuição encerrada como failed.
func TestDeliveryFailure(t *testing.T) {
	f := newFixture(t, "insucesso")
	var d deliveries.Delivery
	steps := []func(ctx context.Context, tx pgx.Tx) error{
		func(ctx context.Context, tx pgx.Tx) error {
			var err error
			d, err = deliveries.Assign(ctx, tx, f.ownerID, f.order.DeliveryID, f.courierA.ID, 1)
			if err != nil {
				return err
			}
			_, err = orders.Advance(ctx, tx, f.ownerID, f.order.ID, orders.StatusReady, f.order.Version)
			return err
		},
	}
	for _, s := range steps {
		if err := in(t, f.dispatcher, s); err != nil {
			t.Fatal(err)
		}
	}
	courier := f.asUser(f.courierUA)
	for _, step := range []func(ctx context.Context, tx pgx.Tx) (deliveries.Delivery, error){
		func(ctx context.Context, tx pgx.Tx) (deliveries.Delivery, error) {
			return deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version)
		},
		func(ctx context.Context, tx pgx.Tx) (deliveries.Delivery, error) {
			return deliveries.Depart(ctx, tx, f.courierUA, d.ID, d.Version)
		},
	} {
		if err := in(t, courier, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			d, err = step(ctx, tx)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	err := in(t, courier, func(ctx context.Context, tx pgx.Tx) error {
		_, err := deliveries.Fail(ctx, tx, f.courierUA, d.ID, d.Version, "")
		return err
	})
	if !errors.Is(err, apperr.ErrInvalid) {
		t.Fatalf("insucesso sem motivo: esperava ErrInvalid, veio %v", err)
	}
	if err := in(t, courier, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		d, err = deliveries.Fail(ctx, tx, f.courierUA, d.ID, d.Version, "cliente ausente")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_ = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		var os, reason, endReason string
		_ = tx.QueryRow(ctx, `SELECT status FROM app.orders WHERE id = $1`, f.order.ID).Scan(&os)
		_ = tx.QueryRow(ctx, `SELECT coalesce(failure_reason,'') FROM app.deliveries WHERE id = $1`, d.ID).Scan(&reason)
		_ = tx.QueryRow(ctx, `SELECT coalesce(end_reason,'') FROM app.delivery_assignments WHERE delivery_id = $1`, d.ID).Scan(&endReason)
		if d.Status != deliveries.StatusFailed || os != "delivery_failed" || reason != "cliente ausente" || endReason != "failed" {
			t.Errorf("estado após insucesso: entrega=%s pedido=%s motivo=%q fim=%q", d.Status, os, reason, endReason)
		}
		return nil
	})
}
