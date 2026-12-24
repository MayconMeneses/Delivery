package scenarios

import (
	"context"
	"math"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/api"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/httpapi"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/db"
	"github.com/delivery/backend/internal/routing"
	"github.com/delivery/backend/internal/tracking"
)

// newTrackingAPI sobe a API com o rastreamento ligado ou desligado (D-09: desligado por padrão).
func newTrackingAPI(t *testing.T, on bool) *httptest.Server {
	t.Helper()
	svc := auth.New(appPool)
	svc.IPLimit, svc.LinkLimit = 1_000_000, 1_000_000
	srv := httptest.NewServer(httpapi.New(httpapi.Config{
		Auth: svc, AllowedOrigins: map[string]bool{"http://painel.teste": true},
		Health: appPool.Ping, OpenAPI: api.OpenAPI, Tracking: on,
	}))
	t.Cleanup(srv.Close)
	return srv
}

// agePositions envelhece as posições de um entregador (só para o teste; a aplicação não altera).
func agePositions(t *testing.T, tenantID, courierID, interval string) {
	t.Helper()
	operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE app.courier_positions SET received_at = received_at - $2::interval WHERE courier_id = $1`, courierID, interval)
		return err
	})
}

func positionsOf(t *testing.T, f fixture, courierID string) int {
	t.Helper()
	var n int
	err := db.InTenant(context.Background(), appPool, f.dispatcher, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM app.courier_positions WHERE courier_id = $1`, courierID).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Posição do entregador (D-09 de 2026-12-18).
func TestHTTPCourierTracking(t *testing.T) {
	f := newFixture(t, "http-track")
	other := newFixture(t, "http-track-outro")
	on, off := newTrackingAPI(t, true), newTrackingAPI(t, false)
	emailB := strings.Replace(f.courierEmailA, "courier0-", "courier1-", 1)
	login := func(srv *httptest.Server, email string) *client {
		c := newClient(t, srv)
		expect(t, c.login(email, testPassword), 200, "login "+email)
		return c
	}
	owner, courierA, courierB := login(on, f.ownerEmail), login(on, f.courierEmailA), login(on, emailB)
	dispatcher := login(on, addStaff(t, f, "dispatcher"))
	otherOwner := login(on, other.ownerEmail)
	const pos, live = "/api/v1/courier/positions", "/api/v1/couriers/live"
	point := map[string]any{"lat": -4.4101, "lng": -40.9021, "accuracy_m": 12.5}
	liveOf := func(c *client) []tracking.Live {
		t.Helper()
		var l []tracking.Live
		r := c.do("GET", live, nil, "", nil)
		expect(t, r, 200, "posições ao vivo")
		r.json(t, &l)
		return l
	}
	find := func(l []tracking.Live, courierID string) *tracking.Live {
		for i := range l {
			if l[i].CourierID == courierID {
				return &l[i]
			}
		}
		return nil
	}

	t.Run("desligado no servidor: não recebe nem mostra; histórico continua acessível", func(t *testing.T) {
		onTheWay(t, f)
		offA, offOwner := login(off, f.courierEmailA), login(off, f.ownerEmail)
		var cfg struct {
			Enabled bool `json:"enabled"`
		}
		r := offA.do("GET", "/api/v1/courier/tracking", nil, "", nil)
		expect(t, r, 200, "configuração")
		r.json(t, &cfg)
		if cfg.Enabled {
			t.Fatal("rastreamento ligado sem DELIVERY_TRACKING_ENABLED")
		}
		expect(t, offA.do("POST", pos, point, "", nil), 404, "envio com rastreamento desligado")
		expect(t, offOwner.do("GET", live, nil, "", nil), 404, "mapa com rastreamento desligado")
		expect(t, offA.do("GET", pos, nil, "", nil), 200, "histórico próprio com rastreamento desligado")
		if n := positionsOf(t, f, f.courierA.ID); n != 0 {
			t.Fatalf("desligado gravou %d posição(ões)", n)
		}
	})

	t.Run("só com entrega a caminho, e sempre o entregador logado", func(t *testing.T) {
		// A já tem entrega a caminho (subteste anterior). B não tem nada.
		expect(t, courierB.do("POST", pos, point, "", nil), 409, "sem entrega a caminho")
		// B com entrega coletada, mas ainda não saiu: continua fora da janela.
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			o, err := newOrder(ctx, tx, f, f.address.ID)
			if err != nil {
				return err
			}
			if _, err = orders.Advance(ctx, tx, f.ownerID, o.ID, "ready", o.Version); err != nil {
				return err
			}
			d, err := deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, f.courierB.ID, 1)
			if err != nil {
				return err
			}
			_, err = deliveries.PickUp(ctx, tx, f.courierUB, d.ID, d.Version)
			return err
		})
		expect(t, courierB.do("POST", pos, point, "", nil), 409, "coletada sem sair")
		if n := positionsOf(t, f, f.courierB.ID); n != 0 {
			t.Fatalf("B fora da janela gravou %d", n)
		}

		withID := map[string]any{"lat": -4.41, "lng": -40.90, "accuracy_m": 10, "courier_id": f.courierB.ID}
		expect(t, courierA.do("POST", pos, withID, "", nil), 422, "entregador no corpo (campo desconhecido)")
		expect(t, courierA.do("POST", pos, map[string]any{"lat": 91, "lng": 0, "accuracy_m": 10}, "", nil), 422, "latitude inválida")
		expect(t, courierA.do("POST", pos, map[string]any{"lat": -4.41, "lng": -40.9, "accuracy_m": 0}, "", nil), 422, "precisão zero")
		expect(t, courierA.do("POST", pos, map[string]any{"lat": -4.41, "lng": -40.9, "accuracy_m": 9000}, "", nil), 422, "precisão grande demais")
		expect(t, courierA.do("POST", pos, point, "", map[string]string{}), 403, "sem cabeçalho CSRF")

		var res tracking.Result
		old := map[string]any{"lat": -4.4101, "lng": -40.9021, "accuracy_m": 12.5, "device_at": "2020-01-01T00:00:00Z"}
		r := courierA.do("POST", pos, old, "", nil)
		expect(t, r, 201, "posição de A")
		r.json(t, &res)
		if !res.Stored {
			t.Fatal("primeira posição não gravada")
		}
		r = courierA.do("POST", pos, point, "", nil)
		expect(t, r, 201, "rajada")
		r.json(t, &res)
		if res.Stored || positionsOf(t, f, f.courierA.ID) != 1 {
			t.Fatalf("rajada gravada: %+v, %d", res, positionsOf(t, f, f.courierA.ID))
		}
		expect(t, owner.do("POST", pos, point, "", nil), 404, "dono não é entregador")
	})

	t.Run("quem vê o mapa e o que vê", func(t *testing.T) {
		for _, role := range []string{"attendant", "auditor"} {
			c := login(on, addStaff(t, f, role))
			expect(t, c.do("GET", live, nil, "", nil), 403, role+" no mapa")
		}
		expect(t, courierA.do("GET", live, nil, "", nil), 403, "entregador no mapa")

		l := liveOf(dispatcher)
		a := find(l, f.courierA.ID)
		if a == nil || a.Lat == nil || math.Abs(*a.Lat+4.4101) > 1e-6 || math.Abs(*a.Lng+40.9021) > 1e-6 || !a.Fresh || a.InTransit != 1 {
			t.Fatalf("A no mapa: %+v", a)
		}
		// A hora que vale é a do servidor, não a do aparelho (2020).
		if a.ReceivedAt == nil || time.Since(*a.ReceivedAt) > time.Minute || *a.AgeSeconds > 60 {
			t.Fatalf("hora da posição: %+v", a)
		}
		if find(l, f.courierB.ID) != nil {
			t.Fatal("B (coletou, não saiu) apareceu no mapa")
		}
		if len(liveOf(owner)) != len(l) {
			t.Fatal("dono e despachante veem listas diferentes")
		}
		if find(liveOf(otherOwner), f.courierA.ID) != nil {
			t.Fatal("outro estabelecimento vê o entregador")
		}

		// Coleta há 10 min: o ponto envelhecido continua sendo desta viagem.
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE app.deliveries SET picked_up_at = now() - interval '10 minutes' WHERE courier_id = $1 AND status = 'in_transit'`, f.courierA.ID)
			return err
		})
		agePositions(t, f.tenantID, f.courierA.ID, "3 minutes")
		a = find(liveOf(dispatcher), f.courierA.ID)
		if a == nil || a.Fresh || a.AgeSeconds == nil || *a.AgeSeconds < 180 {
			t.Fatalf("posição velha tratada como atual: %+v", a)
		}
	})

	t.Run("entregador vê o próprio trajeto, e só o dele", func(t *testing.T) {
		var h tracking.History
		r := courierA.do("GET", pos, nil, "", nil)
		expect(t, r, 200, "trajeto de A")
		r.json(t, &h)
		if len(h.Points) != 1 || h.RetentionDays != 30 || h.Points[0].DeviceAt == nil || h.Points[0].DeviceAt.UTC().Year() != 2020 {
			t.Fatalf("trajeto de A: %+v", h)
		}
		r = courierB.do("GET", pos, nil, "", nil)
		expect(t, r, 200, "trajeto de B")
		r.json(t, &h)
		if len(h.Points) != 0 {
			t.Fatalf("B vê pontos que não são dele: %+v", h)
		}
		expect(t, courierA.do("GET", pos+"?date=2020-13-01", nil, "", nil), 422, "data inválida")
		r = courierA.do("GET", pos+"?date=2020-01-01", nil, "", nil)
		expect(t, r, 200, "outro dia")
		r.json(t, &h)
		if len(h.Points) != 0 || h.Date != "2020-01-01" {
			t.Fatalf("outro dia: %+v", h)
		}
	})

	t.Run("depois da última conclusão sai do mapa e para de receber", func(t *testing.T) {
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT id::text, version FROM app.deliveries WHERE courier_id = $1 AND status = 'in_transit'`, f.courierA.ID)
			if err != nil {
				return err
			}
			type dv struct {
				id string
				v  int32
			}
			var ds []dv
			for rows.Next() {
				var d dv
				if err := rows.Scan(&d.id, &d.v); err != nil {
					return err
				}
				ds = append(ds, d)
			}
			rows.Close()
			for _, d := range ds {
				if _, err := deliveries.Complete(ctx, tx, f.courierUA, d.id, d.v); err != nil {
					return err
				}
			}
			return rows.Err()
		})
		if find(liveOf(dispatcher), f.courierA.ID) != nil {
			t.Fatal("A continua no mapa depois de concluir")
		}
		expect(t, courierA.do("POST", pos, point, "", nil), 409, "posição depois da última conclusão")

		// Nova viagem: até chegar o primeiro ponto dela, o mapa não mostra o ponto da anterior.
		onTheWay(t, f)
		a := find(liveOf(dispatcher), f.courierA.ID)
		if a == nil || a.Lat != nil || a.ReceivedAt != nil {
			t.Fatalf("nova viagem mostra posição da anterior: %+v", a)
		}
	})
}

// Trajeto guardado 30 dias (D-09); a limpeza roda como migrator e o banco limita o que apaga.
func TestPositionRetentionPurge(t *testing.T) {
	f := newFixture(t, "ret-posicao")
	onTheWay(t, f)
	record := func() {
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tracking.Record(ctx, tx, f.courierUA, tracking.Input{Lat: -4.41, Lng: -40.90, AccuracyM: 10})
			return err
		})
	}
	record()
	agePositions(t, f.tenantID, f.courierA.ID, "31 days")
	record()
	agePositions(t, f.tenantID, f.courierA.ID, "1 day") // 32 e 1 dia
	record()
	agePositions(t, f.tenantID, f.courierA.ID, "28 days")
	// Estado: 60, 29 e 28 dias. Só a de 60 dias passou do prazo.
	if n := positionsOf(t, f, f.courierA.ID); n != 3 {
		t.Fatalf("esperava 3 posições, veio %d", n)
	}

	err := db.InTenant(context.Background(), appPool, f.dispatcher, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `DELETE FROM app.courier_positions WHERE courier_id = $1`, f.courierA.ID)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "42501") {
		t.Fatalf("delivery_app apagou posição: %v", err)
	}
	err = db.InTenant(context.Background(), appPool, f.dispatcher, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE app.courier_positions SET received_at = now() WHERE courier_id = $1`, f.courierA.ID)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "42501") {
		t.Fatalf("delivery_app alterou posição: %v", err)
	}

	conn := migratorConn(t)
	ctx := context.Background()
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM app.courier_positions WHERE courier_id = $1`, f.courierA.ID)
		if err == nil && tag.RowsAffected() != 0 {
			t.Fatalf("delete sem a marca de limpeza apagou %d", tag.RowsAffected())
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Com a marca, mas pedindo tudo: a política só deixa sair o que venceu.
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.position_purge', 'on', true)`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM app.courier_positions WHERE courier_id = $1`, f.courierA.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n := positionsOf(t, f, f.courierA.ID); n != 2 {
		t.Fatalf("depois da limpeza: %d posições (esperava 2: 29 e 28 dias)", n)
	}

	agePositions(t, f.tenantID, f.courierA.ID, "3 days") // 32 e 31 dias
	var got map[string]int64
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var e error
		got, e = tracking.PurgeExpired(ctx, tx)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if got[f.tenantID] != 2 || positionsOf(t, f, f.courierA.ID) != 0 {
		t.Fatalf("purge: %v, restam %d", got, positionsOf(t, f, f.courierA.ID))
	}
	// A hora gravada é sempre a do servidor: quem insere não escolhe uma data antiga.
	var year int
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO app.courier_positions (courier_id, location, accuracy_m, received_at)
			VALUES ($1, public.ST_SetSRID(public.ST_MakePoint(-40.9, -4.41), 4326)::public.geography, 10, '2020-01-01T00:00:00Z')
			RETURNING extract(year FROM received_at)::int`, f.courierA.ID).Scan(&year)
	})
	if year == 2020 {
		t.Fatal("received_at escolhido por quem insere")
	}
}

// Replanejamento parte da posição real (D-09) só se ela for recente e desta viagem; senão,
// volta para a partida estimada.
func TestReplanStartsFromLivePosition(t *testing.T) {
	f := newFixture(t, "replan-gps")
	list := readyOrders(t, f, 2)
	snapshotStart := func() (string, *routing.Point) {
		t.Helper()
		var start string
		var at *routing.Point
		err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			p, err := routing.Snapshot(ctx, tx, routing.PlanInput{})
			if err != nil {
				return err
			}
			for _, c := range p.Couriers {
				if c.ID == f.courierA.ID {
					start = c.Start
					if c.StartNode != 0 {
						pt := p.Starts[c.StartNode-1-len(p.Jobs)]
						at = &pt
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return start, at
	}
	record := func(lat, lng float64) {
		t.Helper()
		must(t, f, func(ctx context.Context, tx pgx.Tx) error {
			r, err := tracking.Record(ctx, tx, f.courierUA, tracking.Input{Lat: lat, Lng: lng, AccuracyM: 15})
			if err == nil && !r.Stored {
				t.Fatal("posição não gravada")
			}
			return err
		})
	}

	// A leva as duas; a primeira já saiu.
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		for i, o := range list {
			d, err := deliveries.Assign(ctx, tx, f.ownerID, o.DeliveryID, f.courierA.ID, 1)
			if err != nil {
				return err
			}
			if d, err = deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
				return err
			}
			if i == 0 {
				if _, err = deliveries.Depart(ctx, tx, f.courierUA, d.ID, d.Version); err != nil {
					return err
				}
			}
		}
		return nil
	})

	// Coleta há 10 min: a posição envelhecida abaixo continua sendo desta viagem, e só o
	// frescor decide.
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE app.deliveries SET picked_up_at = now() - interval '10 minutes' WHERE courier_id = $1 AND status IN ('picked_up','in_transit')`, f.courierA.ID)
		return err
	})
	record(-4.4201, -40.9101)
	if start, at := snapshotStart(); start != routing.StartLive || at == nil || math.Abs(at.Lat+4.4201) > 1e-6 || math.Abs(at.Lng+40.9101) > 1e-6 {
		t.Fatalf("posição recente não usada: %q %+v", start, at)
	}
	plan := storePlan(t, f, nil)
	for _, r := range plan.Routes {
		if r.CourierID == f.courierA.ID && r.Start != routing.StartLive {
			t.Fatalf("rota gravada com partida %q", r.Start)
		}
	}

	agePositions(t, f.tenantID, f.courierA.ID, "3 minutes")
	if start, _ := snapshotStart(); start != routing.StartInExecution {
		t.Fatalf("posição velha usada como partida: %q", start)
	}

	// Posição recente, mas anterior à coleta do que ele leva agora (de outra viagem): não vale.
	record(-4.4301, -40.9201)
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE app.deliveries SET picked_up_at = now() + interval '1 minute' WHERE courier_id = $1 AND status IN ('picked_up','in_transit')`, f.courierA.ID)
		return err
	})
	if start, _ := snapshotStart(); start != routing.StartInExecution {
		t.Fatalf("posição de antes da coleta usada como partida: %q", start)
	}
}
