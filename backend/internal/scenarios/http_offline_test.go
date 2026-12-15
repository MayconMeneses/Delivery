package scenarios

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/ids"
)

// Passos que o entregador registrou sem rede e que chegam depois (M4, parte 1).
// Sessão revogada antes do envio: TestRevokedSessionRejectsLateCommands.
func TestHTTPOfflineCourierSteps(t *testing.T) {
	f := newFixture(t, "http-offline")
	srv := newAPI(t, nil)
	c, courier := newClient(t, srv), newClient(t, srv)
	expect(t, c.login(f.ownerEmail, testPassword), 200, "login")
	expect(t, courier.login(f.courierEmailA, testPassword), 200, "login entregador")

	ready := func() deliveries.Delivery {
		var d deliveries.Delivery
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			o, err := newOrder(ctx, tx, f, f.address.ID)
			if err != nil {
				return err
			}
			if _, err = orders.Advance(ctx, tx, f.ownerID, o.ID, "ready", o.Version); err != nil {
				return err
			}
			d, err = deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, f.courierA.ID, 1)
			return err
		})
		return d
	}
	step := func(d deliveries.Delivery, name string, version int32, deviceAt any, key string) resp {
		body := map[string]any{"expected_version": version}
		if deviceAt != nil {
			body["device_at"] = deviceAt
		}
		return courier.do("POST", "/api/v1/deliveries/"+d.ID+"/"+name, body, key, nil)
	}

	t.Run("hora do aparelho vai só para a auditoria", func(t *testing.T) {
		d := ready()
		device := time.Now().Add(-40 * time.Minute).UTC().Truncate(time.Second)
		before := time.Now().Add(-time.Minute)
		expect(t, step(d, "pickup", d.Version, device.Format(time.RFC3339), ids.New()), 200, "coleta registrada sem rede")
		var pickedAt time.Time
		var after []byte
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT picked_up_at FROM app.deliveries WHERE id = $1`, d.ID).Scan(&pickedAt); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `SELECT after FROM app.audit_log WHERE entity_id = $1 AND action = 'delivery.picked_up'`, d.ID).Scan(&after)
		})
		if pickedAt.Before(before) {
			t.Fatalf("o horário da coleta veio do aparelho: %v", pickedAt)
		}
		var rec struct {
			Status   string    `json:"status"`
			DeviceAt time.Time `json:"device_at"`
		}
		if err := json.Unmarshal(after, &rec); err != nil || !rec.DeviceAt.Equal(device) || rec.Status != deliveries.StatusPickedUp {
			t.Fatalf("auditoria sem a hora do aparelho: %s (%v)", after, err)
		}
		expect(t, step(d, "depart", d.Version+1, "ontem", ids.New()), 422, "hora do aparelho inválida")
	})

	t.Run("fila enviada em ordem com versões previstas; reenvio atrasado não repete", func(t *testing.T) {
		d := ready()
		keys := []string{ids.New(), ids.New(), ids.New()}
		first := step(d, "pickup", d.Version, nil, keys[0])
		expect(t, first, 200, "coleta")
		expect(t, step(d, "depart", d.Version+1, nil, keys[1]), 200, "saída")
		expect(t, step(d, "complete", d.Version+2, nil, keys[2]), 200, "conclusão")
		// O aparelho não recebeu a resposta da coleta e manda de novo, já com a entrega concluída.
		again := step(d, "pickup", d.Version, nil, keys[0])
		expect(t, again, 200, "reenvio atrasado")
		if again.h.Get("Idempotent-Replayed") != "true" || string(again.body) != string(first.body) {
			t.Fatalf("reenvio executou de novo: %s", again.body)
		}
		var status string
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT status FROM app.deliveries WHERE id = $1`, d.ID).Scan(&status)
		})
		if status != deliveries.StatusDelivered {
			t.Fatalf("o reenvio mexeu na entrega: %s", status)
		}
	})

	t.Run("pedido cancelado enquanto o entregador estava sem rede", func(t *testing.T) {
		d := ready()
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			o, err := orders.Get(ctx, tx, d.OrderID)
			if err != nil {
				return err
			}
			_, err = orders.Cancel(ctx, tx, f.ownerID, o.ID, "cliente desistiu", o.Version)
			return err
		})
		expect(t, step(d, "pickup", d.Version, time.Now().UTC().Format(time.RFC3339), ids.New()), 409, "coleta de entrega cancelada")
		var status string
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT status FROM app.deliveries WHERE id = $1`, d.ID).Scan(&status)
		})
		if status != deliveries.StatusCancelled {
			t.Fatalf("entrega cancelada mudou: %s", status)
		}
	})
}
