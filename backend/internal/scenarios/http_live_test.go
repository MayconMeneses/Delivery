package scenarios

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/net/websocket"

	"github.com/delivery/backend/api"
	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/httpapi"
	"github.com/delivery/backend/internal/live"
	"github.com/delivery/backend/internal/orders"
)

const liveOrigin = "http://painel.teste"

// liveAPI sobe a API com o canal de tempo real escutando o banco de testes.
func liveAPI(t *testing.T) (*httptest.Server, *live.Hub) {
	t.Helper()
	hub := live.NewHub(nil)
	ctx, cancel := context.WithCancel(context.Background())
	dsn := env("DELIVERY_APP_DSN", "postgres://delivery_app:dev_app_pw@localhost:5433/delivery_test?sslmode=disable")
	go hub.Listen(ctx, func(ctx context.Context) (*pgx.Conn, error) { return pgx.Connect(ctx, dsn) })
	svc := auth.New(appPool)
	svc.IPLimit = 1_000_000
	srv := httptest.NewServer(httpapi.New(httpapi.Config{
		Auth: svc, AllowedOrigins: map[string]bool{liveOrigin: true}, Health: appPool.Ping, OpenAPI: api.OpenAPI,
		Live: hub, LiveRecheck: 300 * time.Millisecond,
	}))
	t.Cleanup(func() { cancel(); hub.Close(); srv.Close() })
	waitFor(t, "escuta do banco", hub.Listening)
	return srv, hub
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("esperando %s", what)
}

type liveConn struct {
	t  *testing.T
	ws *websocket.Conn
	in chan live.Wire
}

// dial abre o canal com o cookie de sessão do cliente e já consome o resync inicial.
func dial(t *testing.T, srv *httptest.Server, c *client) *liveConn {
	t.Helper()
	cfg, err := websocket.NewConfig("ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/events", liveOrigin)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(srv.URL)
	for _, ck := range c.c.Jar.Cookies(u) {
		cfg.Header.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		t.Fatalf("abrir canal: %v", err)
	}
	lc := &liveConn{t: t, ws: ws, in: make(chan live.Wire, 64)}
	go func() {
		defer close(lc.in)
		for {
			var w live.Wire
			if websocket.JSON.Receive(ws, &w) != nil {
				return
			}
			if w.Type != "ping" {
				lc.in <- w
			}
		}
	}()
	t.Cleanup(func() { ws.Close() })
	if w := lc.next(2 * time.Second); w == nil || w.Type != "resync" {
		t.Fatalf("canal não começou com resync: %+v", w)
	}
	return lc
}

// next devolve a próxima mensagem, ou nil se nada chegar no prazo.
func (l *liveConn) next(wait time.Duration) *live.Wire {
	select {
	case w, ok := <-l.in:
		if !ok {
			return nil
		}
		return &w
	case <-time.After(wait):
		return nil
	}
}

// expect espera um aviso do tipo e entidade dados, ignorando outros.
func (l *liveConn) expect(typ, entityID string) {
	l.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		w := l.next(time.Until(deadline))
		if w == nil {
			break
		}
		if w.Type == typ && (entityID == "" || w.EntityID == entityID) {
			return
		}
	}
	l.t.Fatalf("aviso %s %s não chegou", typ, entityID)
}

// silent confere que nada chega em pouco tempo (ou só avisos que não sejam do id dado).
func (l *liveConn) silent(entityID string) {
	l.t.Helper()
	deadline := time.Now().Add(600 * time.Millisecond)
	for time.Now().Before(deadline) {
		w := l.next(time.Until(deadline))
		if w == nil {
			return
		}
		if entityID == "" || w.EntityID == entityID {
			l.t.Fatalf("aviso que não devia chegar: %+v", *w)
		}
	}
}

func upgrade(t *testing.T, srv *httptest.Server, c *client, origin string) int {
	t.Helper()
	req, _ := http.NewRequest("GET", srv.URL+"/api/v1/events", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	hc := http.Client{Jar: nil}
	if c != nil {
		hc.Jar = c.c.Jar
	}
	res, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestHTTPLiveEvents(t *testing.T) {
	srv, _ := liveAPI(t)
	a, b := newFixture(t, "live-a"), newFixture(t, "live-b")
	ownerA, ownerB, courierA := newClient(t, srv), newClient(t, srv), newClient(t, srv)
	expect(t, ownerA.login(a.ownerEmail, testPassword), 200, "login dono A")
	expect(t, ownerB.login(b.ownerEmail, testPassword), 200, "login dono B")
	expect(t, courierA.login(a.courierEmailA, testPassword), 200, "login entregador A")

	t.Run("canal exige sessão e origem permitida", func(t *testing.T) {
		if s := upgrade(t, srv, nil, liveOrigin); s != 401 {
			t.Fatalf("sem sessão: %d", s)
		}
		if s := upgrade(t, srv, ownerA, "https://outro.site"); s != 403 {
			t.Fatalf("origem de outro site: %d", s)
		}
		if s := upgrade(t, srv, ownerA, ""); s != 403 {
			t.Fatalf("sem origem: %d", s)
		}
	})

	la, lb, lc := dial(t, srv, ownerA), dial(t, srv, ownerB), dial(t, srv, courierA)

	t.Run("cada um vê só o que é seu", func(t *testing.T) {
		var orderID, deliveryID string
		must(t, a, func(ctx context.Context, tx pgx.Tx) error {
			o, err := newOrder(ctx, tx, a, a.address.ID)
			orderID, deliveryID = o.ID, o.DeliveryID
			return err
		})
		la.expect("order.created", orderID)
		lb.silent("")      // outro estabelecimento
		lc.silent(orderID) // pedido sem entregador
		must(t, a, func(ctx context.Context, tx pgx.Tx) error {
			_, err := deliveries.Assign(ctx, tx, a.ownerID, deliveryID, a.courierA.ID, 1)
			return err
		})
		la.expect("delivery.assigned", deliveryID)
		lc.expect("delivery.assigned", deliveryID)
		lb.silent("")

		// A loja marca o pedido como pronto: o entregador da entrega fica sabendo (pode coletar).
		must(t, a, func(ctx context.Context, tx pgx.Tx) error {
			o, err := orders.Get(ctx, tx, orderID)
			if err != nil {
				return err
			}
			for _, to := range []string{"preparing", "ready"} {
				if o, err = orders.Advance(ctx, tx, a.ownerID, o.ID, to, o.Version); err != nil {
					return err
				}
			}
			return nil
		})
		lc.expect("order.status_changed", orderID)

		// Entrega de outro entregador do mesmo estabelecimento: A não fica sabendo.
		var otherID string
		must(t, a, func(ctx context.Context, tx pgx.Tx) error {
			o, err := newOrder(ctx, tx, a, a.address.ID)
			if err != nil {
				return err
			}
			otherID = o.DeliveryID
			_, err = deliveries.Assign(ctx, tx, a.ownerID, otherID, a.courierB.ID, 1)
			return err
		})
		la.expect("delivery.assigned", otherID)
		lc.silent(otherID)

		// Entrega que era de A passa para B: A fica sabendo que a perdeu.
		var movedID string
		must(t, a, func(ctx context.Context, tx pgx.Tx) error {
			o, err := newOrder(ctx, tx, a, a.address.ID)
			if err != nil {
				return err
			}
			movedID = o.DeliveryID
			d, err := deliveries.Assign(ctx, tx, a.ownerID, movedID, a.courierA.ID, 1)
			if err != nil {
				return err
			}
			_, err = deliveries.Assign(ctx, tx, a.ownerID, movedID, a.courierB.ID, d.Version)
			return err
		})
		lc.expect("delivery.assigned", movedID) // atribuída a A
		lc.expect("delivery.assigned", movedID) // passada para B

		// Pedido cancelado pela loja: o entregador que tinha a entrega fica sabendo na hora.
		must(t, a, func(ctx context.Context, tx pgx.Tx) error {
			o, err := orders.Get(ctx, tx, orderID)
			if err != nil {
				return err
			}
			_, err = orders.Cancel(ctx, tx, a.ownerID, o.ID, "cliente desistiu", o.Version)
			return err
		})
		lc.expect("delivery.cancelled", deliveryID)
	})

	t.Run("comando desfeito não avisa", func(t *testing.T) {
		var orderID string
		err := in(t, a.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			o, err := newOrder(ctx, tx, a, a.address.ID)
			if err != nil {
				return err
			}
			orderID = o.ID
			return errors.New("desfaz")
		})
		if err == nil || orderID == "" {
			t.Fatalf("a transação devia ter sido desfeita: %v", err)
		}
		la.silent(orderID)
	})

	t.Run("queda da escuta do banco gera resync", func(t *testing.T) {
		must(t, a, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
				WHERE query = 'LISTEN `+live.Channel+`' AND pid <> pg_backend_pid()
				  AND datname = current_database()`)
			return err
		})
		la.expect("resync", "")
	})

	t.Run("sessão revogada fecha o canal", func(t *testing.T) {
		err := auth.New(appPool).InSession(context.Background(), ownerToken(t, ownerA, srv), access.SessionsRevokeAny,
			func(ctx context.Context, tx pgx.Tx, p auth.Principal) error {
				_, err := auth.RevokeUserSessions(ctx, tx, p, a.courierUA, "aparelho perdido")
				return err
			})
		if err != nil {
			t.Fatal(err)
		}
		timeout := time.After(3 * time.Second)
		for {
			select {
			case _, ok := <-lc.in:
				if !ok {
					return // canal fechado
				}
			case <-timeout:
				t.Fatal("canal do entregador continuou aberto depois da revogação")
			}
		}
	})
}

func ownerToken(t *testing.T, c *client, srv *httptest.Server) string {
	u, _ := url.Parse(srv.URL)
	for _, ck := range c.c.Jar.Cookies(u) {
		if ck.Name == "session" {
			return ck.Value
		}
	}
	t.Fatal("sem cookie de sessão")
	return ""
}
