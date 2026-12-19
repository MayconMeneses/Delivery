// Comando loadtest: teste de carga do piloto (M5). Monta estabelecimentos fictícios numa base
// própria (o nome precisa começar com delivery_load) e simula a operação contra a API real:
//   - despachante por estabelecimento: cria pedidos no ritmo pedido, marca pronto, atribui,
//     atualiza o painel a cada 15 s e pede proposta de rota a cada 5 min;
//   - entregador: atualiza a tela a cada 20 s, coleta, sai e conclui.
//
// As sessões são criadas aqui dentro (mesma função de login da API, sem passar pelo limite por IP
// da rota HTTP); a senha de cada usuário é aleatória, fica só na memória e nunca é impressa.
//
//	DELIVERY_APP_DSN=postgres://delivery_app:...@[::1]:5433/delivery_load?sslmode=disable \
//	go run ./cmd/loadtest -api http://127.0.0.1:8093 -tenants 5 -couriers 9 -orders-per-hour 180 -duration 10m
//
// Critérios (propostos no M0, §"Metas"): p95 < 300 ms nas leituras e < 500 ms nos comandos;
// nenhum erro de servidor ou de rede; nenhuma recusa inesperada.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	mrand "math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/couriers"
	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/platform/db"
	"github.com/delivery/backend/internal/routing"
	"github.com/delivery/backend/internal/tenancy"
)

type config struct {
	api           string
	tenants       int
	couriers      int
	ordersPerHour float64
	duration      time.Duration
	panelEvery    time.Duration
	courierEvery  time.Duration
	planEvery     time.Duration
	pickupAfter   time.Duration
	deliverAfter  time.Duration
	out           string
	readP95Limit  time.Duration
	commandP95Lim time.Duration
	center        [2]float64
}

func main() {
	var c config
	flag.StringVar(&c.api, "api", "http://127.0.0.1:8093", "endereço da API (ligada à base delivery_load)")
	flag.IntVar(&c.tenants, "tenants", 5, "estabelecimentos")
	flag.IntVar(&c.couriers, "couriers", 9, "entregadores por estabelecimento")
	flag.Float64Var(&c.ordersPerHour, "orders-per-hour", 180, "pedidos por hora, somando todos os estabelecimentos")
	flag.DurationVar(&c.duration, "duration", 10*time.Minute, "duração da carga")
	flag.DurationVar(&c.panelEvery, "panel-every", 15*time.Second, "atualização do painel")
	flag.DurationVar(&c.courierEvery, "courier-every", 20*time.Second, "atualização da tela do entregador")
	flag.DurationVar(&c.planEvery, "plan-every", 5*time.Minute, "proposta de rota por estabelecimento (0 = nunca)")
	flag.DurationVar(&c.pickupAfter, "pickup-after", time.Minute, "tempo até a coleta depois de atribuída")
	flag.DurationVar(&c.deliverAfter, "deliver-after", 3*time.Minute, "tempo na rua até concluir")
	flag.StringVar(&c.out, "out", "", "arquivo JSON com o resultado (opcional)")
	flag.DurationVar(&c.readP95Limit, "read-p95", 300*time.Millisecond, "meta p95 das leituras")
	flag.DurationVar(&c.commandP95Lim, "command-p95", 500*time.Millisecond, "meta p95 dos comandos")
	flag.Parse()
	c.center = [2]float64{-4.4101, -40.9021} // Croatá-CE
	if err := run(c); err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		os.Exit(1)
	}
}

func run(c config) error {
	dsn := os.Getenv("DELIVERY_APP_DSN")
	u, err := url.Parse(dsn)
	if err != nil || !strings.HasPrefix(strings.TrimPrefix(u.Path, "/"), "delivery_load") {
		return errors.New("DELIVERY_APP_DSN precisa apontar para uma base delivery_load* (nunca a de uso)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.duration+10*time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()

	t0 := time.Now()
	tenants, err := setup(ctx, pool, c)
	if err != nil {
		return fmt.Errorf("montagem: %w", err)
	}
	fmt.Printf("montagem: %d estabelecimentos, %d entregadores em %.1f s\n", len(tenants), len(tenants)*c.couriers, time.Since(t0).Seconds())

	m := newMetrics()
	h := &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 256}}
	runCtx, stop := context.WithTimeout(ctx, c.duration)
	defer stop()
	var wg sync.WaitGroup
	start := time.Now()
	for _, t := range tenants {
		wg.Add(1)
		go func() { defer wg.Done(); dispatcher(runCtx, c, h, m, t) }()
		for _, cr := range t.couriers {
			wg.Add(1)
			go func() { defer wg.Done(); courier(runCtx, c, h, m, cr) }()
		}
	}
	wg.Wait()
	return m.report(c, time.Since(start))
}

// ---- montagem ----

type courierUser struct {
	token, courierID string
}

type tenant struct {
	name, token, customerID string
	addresses               []string
	couriers                []courierUser
}

func secret() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func setup(ctx context.Context, pool *pgxpool.Pool, c config) ([]tenant, error) {
	svc := auth.New(pool)
	svc.IPLimit = math.MaxInt32 // sessões criadas aqui dentro; o limite da rota HTTP não entra no teste
	run := secret()[:6]
	login := func(email, pass string) (string, error) {
		r, err := svc.Login(ctx, auth.LoginInput{Email: email, Password: pass, IP: "127.0.0.1", UserAgent: "loadtest"})
		return r.Token, err
	}
	var out []tenant
	for i := 0; i < c.tenants; i++ {
		pass := secret()
		ownerEmail := fmt.Sprintf("carga-%s-dono%d@teste.invalid", run, i)
		p, err := tenancy.Provision(ctx, pool, fmt.Sprintf("Carga %s %d", run, i), tenancy.NewUser{Email: ownerEmail, Name: "Dono carga", Password: pass})
		if err != nil {
			return nil, err
		}
		t := tenant{name: fmt.Sprintf("estab%d", i)}
		type cu struct{ email, uid string }
		var cus []cu
		err = db.InTenant(ctx, pool, db.Scope{TenantID: p.TenantID, UserID: p.OwnerID}, func(tx pgx.Tx) error {
			lat, lng := c.center[0], c.center[1]
			if _, err := routing.SetOrigin(ctx, tx, p.OwnerID, routing.OriginInput{Lat: &lat, Lng: &lng}); err != nil {
				return err
			}
			cust, err := customers.Create(ctx, tx, p.OwnerID, customers.CreateInput{Name: "Cliente carga", Phone: "88999990000"})
			if err != nil {
				return err
			}
			t.customerID = cust.ID
			for k := 0; k < 20; k++ {
				la := c.center[0] + (mrand.Float64()-0.5)*0.02
				ln := c.center[1] + (mrand.Float64()-0.5)*0.02
				a, err := customers.AddAddress(ctx, tx, p.OwnerID, cust.ID, customers.AddressInput{
					Street: fmt.Sprintf("Rua Fictícia %d", k), Number: "1", City: "Croatá", State: "CE",
					Lat: &la, Lng: &ln, LocationConfirmed: true,
				})
				if err != nil {
					return err
				}
				t.addresses = append(t.addresses, a.ID)
			}
			for k := 0; k < c.couriers; k++ {
				email := fmt.Sprintf("carga-%s-e%d-%d@teste.invalid", run, i, k)
				uid, err := tenancy.CreateUser(ctx, tx, tenancy.NewUser{Email: email, Name: "Entregador carga", Password: pass})
				if err != nil {
					return err
				}
				if err := tenancy.AddMember(ctx, tx, p.OwnerID, uid, "courier"); err != nil {
					return err
				}
				cr, err := couriers.Create(ctx, tx, p.OwnerID, couriers.CreateInput{UserID: uid, Name: fmt.Sprintf("Entregador %d", k)})
				if err != nil {
					return err
				}
				if _, err := couriers.SetStatus(ctx, tx, p.OwnerID, cr.ID, "available"); err != nil {
					return err
				}
				cus = append(cus, cu{email, cr.ID})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if t.token, err = login(ownerEmail, pass); err != nil {
			return nil, err
		}
		for _, x := range cus {
			tok, err := login(x.email, pass)
			if err != nil {
				return nil, err
			}
			t.couriers = append(t.couriers, courierUser{token: tok, courierID: x.uid})
		}
		out = append(out, t)
	}
	return out, nil
}

// ---- chamadas ----

type sample struct {
	d      time.Duration
	status int // 0 = falha de rede
}

type metrics struct {
	mu   sync.Mutex
	byOp map[string][]sample
}

func newMetrics() *metrics { return &metrics{byOp: map[string][]sample{}} }

func (m *metrics) add(op string, s sample) {
	m.mu.Lock()
	m.byOp[op] = append(m.byOp[op], s)
	m.mu.Unlock()
}

// call faz a requisição e registra o tempo sob o rótulo op. out recebe o JSON (pode ser nil).
func call(ctx context.Context, h *http.Client, m *metrics, c config, token, method, path, op string, body, out any) int {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.api+path, rd)
	if err != nil {
		return 0
	}
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "session", Value: token})
	if method != http.MethodGet {
		req.Header.Set("X-CSRF-Protection", "1")
		req.Header.Set("Idempotency-Key", secret())
	}
	t := time.Now()
	res, err := h.Do(req)
	d := time.Since(t)
	if err != nil {
		if ctx.Err() == nil {
			m.add(op, sample{d, 0})
		}
		return 0
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	m.add(op, sample{d, res.StatusCode})
	if out != nil && res.StatusCode < 300 {
		_ = json.Unmarshal(b, out)
	}
	return res.StatusCode
}

func every(ctx context.Context, d time.Duration, fn func()) {
	// Começo espalhado: clientes reais não atualizam todos no mesmo segundo.
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Duration(mrand.Int64N(int64(d)))):
	}
	tk := time.NewTicker(d)
	defer tk.Stop()
	for {
		fn()
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
	}
}

type order struct {
	ID         string `json:"id"`
	Version    int32  `json:"version"`
	DeliveryID string `json:"delivery_id"`
}

type courierRow struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func dispatcher(ctx context.Context, c config, h *http.Client, m *metrics, t tenant) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		every(ctx, c.panelEvery, func() {
			call(ctx, h, m, c, t.token, "GET", "/api/v1/orders", "GET painel: pedidos", nil, nil)
			call(ctx, h, m, c, t.token, "GET", "/api/v1/couriers", "GET painel: entregadores", nil, nil)
			call(ctx, h, m, c, t.token, "GET", "/api/v1/routes/active", "GET painel: rotas vigentes", nil, nil)
			call(ctx, h, m, c, t.token, "GET", "/api/v1/address-observations", "GET painel: pontos da porta", nil, nil)
		})
	}()
	go func() {
		defer wg.Done()
		if c.planEvery <= 0 {
			return
		}
		every(ctx, c.planEvery, func() {
			call(ctx, h, m, c, t.token, "POST", "/api/v1/route-plans", "POST proposta de rota", map[string]any{"max_stops_per_courier": 4, "reason": "teste de carga"}, nil)
		})
	}()
	// Pedidos: chegada de Poisson com o ritmo deste estabelecimento.
	rate := c.ordersPerHour / float64(c.tenants) / 3600 // por segundo
	for ctx.Err() == nil {
		wait := time.Duration(mrand.ExpFloat64() / rate * float64(time.Second))
		select {
		case <-ctx.Done():
		case <-time.After(wait):
			go newOrder(ctx, c, h, m, t)
		}
	}
	wg.Wait()
}

func newOrder(ctx context.Context, c config, h *http.Client, m *metrics, t tenant) {
	var o order
	body := map[string]any{
		"customer_id": t.customerID, "address_id": t.addresses[mrand.IntN(len(t.addresses))],
		"items":              []map[string]any{{"description": "Marmita", "quantity": 1 + mrand.IntN(3), "unit_price_cents": 2590}},
		"delivery_fee_cents": 700, "payment_method": "pix",
	}
	if call(ctx, h, m, c, t.token, "POST", "/api/v1/orders", "POST criar pedido", body, &o) != 201 {
		return
	}
	if call(ctx, h, m, c, t.token, "POST", "/api/v1/orders/"+o.ID+"/advance", "POST pedido pronto", map[string]any{"to": "ready", "expected_version": o.Version}, &o) >= 300 {
		return
	}
	// Atribui ao primeiro entregador disponível (como o despachante faria pela lista).
	var list []courierRow
	call(ctx, h, m, c, t.token, "GET", "/api/v1/couriers", "GET painel: entregadores", nil, &list)
	mrand.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
	for _, cr := range list {
		if cr.Status != "available" {
			continue
		}
		st := call(ctx, h, m, c, t.token, "POST", "/api/v1/deliveries/"+o.DeliveryID+"/assign", "POST atribuir", map[string]any{"courier_id": cr.ID, "expected_version": 1}, nil)
		if st < 300 || st != 409 && st != 422 {
			return
		}
	}
}

type task struct {
	Delivery struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Version int32  `json:"version"`
	} `json:"delivery"`
	OrderStatus string `json:"order_status"`
}

func courier(ctx context.Context, c config, h *http.Client, m *metrics, cr courierUser) {
	seen := map[string]time.Time{} // entrega -> quando o passo atual começou
	every(ctx, c.courierEvery, func() {
		var tasks []task
		call(ctx, h, m, c, cr.token, "GET", "/api/v1/courier/tasks", "GET entregador: tarefas", nil, &tasks)
		call(ctx, h, m, c, cr.token, "GET", "/api/v1/courier/me", "GET entregador: situação", nil, nil)
		call(ctx, h, m, c, cr.token, "GET", "/api/v1/courier/route-notice", "GET entregador: aviso de rota", nil, nil)
		call(ctx, h, m, c, cr.token, "GET", "/api/v1/courier/cash", "GET entregador: caixa", nil, nil)
		call(ctx, h, m, c, cr.token, "GET", "/api/v1/courier/pay", "GET entregador: ganhos", nil, nil)
		now := time.Now()
		for _, tk := range tasks {
			d := tk.Delivery
			key := d.ID + ":" + d.Status
			since, ok := seen[key]
			if !ok {
				seen[key] = now
				since = now
			}
			step, wait := "", time.Duration(0)
			switch d.Status {
			case "assigned":
				step, wait = "pickup", c.pickupAfter
			case "picked_up":
				step = "depart"
			case "in_transit":
				step, wait = "complete", c.deliverAfter
			}
			if step == "" || now.Sub(since) < wait {
				continue
			}
			call(ctx, h, m, c, cr.token, "POST", "/api/v1/deliveries/"+d.ID+"/"+step, "POST entregador: "+step, map[string]any{"expected_version": d.Version}, nil)
		}
	})
}

// ---- relatório ----

type opResult struct {
	Op        string  `json:"op"`
	Kind      string  `json:"kind"`
	Count     int     `json:"count"`
	Conflicts int     `json:"conflicts_409"`
	Errors    int     `json:"errors"`
	P50ms     float64 `json:"p50_ms"`
	P95ms     float64 `json:"p95_ms"`
	P99ms     float64 `json:"p99_ms"`
	MaxMs     float64 `json:"max_ms"`
	Pass      bool    `json:"pass"`
}

func pct(ds []time.Duration, p float64) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	i := int(math.Ceil(p*float64(len(ds)))) - 1
	if i < 0 {
		i = 0
	}
	return ds[i]
}

func ms(d time.Duration) float64 { return math.Round(float64(d.Microseconds())/10) / 100 }

func (m *metrics) report(c config, elapsed time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ops []string
	for k := range m.byOp {
		ops = append(ops, k)
	}
	sort.Strings(ops)
	var res []opResult
	total, allPass := 0, true
	fmt.Printf("\ncarga: %s, %d estabelecimentos × %d entregadores, %.0f pedidos/h\n", elapsed.Round(time.Second), c.tenants, c.couriers, c.ordersPerHour)
	fmt.Printf("%-34s %6s %5s %4s %8s %8s %8s %8s  %s\n", "operação", "n", "409", "erro", "p50 ms", "p95 ms", "p99 ms", "máx ms", "meta")
	for _, op := range ops {
		ss := m.byOp[op]
		var ds []time.Duration
		r := opResult{Op: op, Count: len(ss)}
		for _, s := range ss {
			ds = append(ds, s.d)
			switch {
			case s.status == 409:
				r.Conflicts++
			case s.status == 0 || s.status >= 400:
				r.Errors++
			}
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		p95 := pct(ds, 0.95)
		r.P50ms, r.P95ms, r.P99ms, r.MaxMs = ms(pct(ds, 0.5)), ms(p95), ms(pct(ds, 0.99)), ms(ds[len(ds)-1])
		limit := c.readP95Limit
		r.Kind = "leitura"
		switch {
		case strings.HasPrefix(op, "POST proposta"):
			r.Kind, limit = "cálculo de rota", 0 // sem meta aprovada: só registrado
		case strings.HasPrefix(op, "POST"):
			r.Kind, limit = "comando", c.commandP95Lim
		}
		r.Pass = r.Errors == 0 && (limit == 0 || p95 < limit)
		meta := "sem meta"
		if limit > 0 {
			meta = fmt.Sprintf("p95 < %d", limit.Milliseconds())
		}
		state := "PASS"
		if !r.Pass {
			state, allPass = "FAIL", false
		}
		fmt.Printf("%-34s %6d %5d %4d %8.1f %8.1f %8.1f %8.1f  %s %s\n", op, r.Count, r.Conflicts, r.Errors, r.P50ms, r.P95ms, r.P99ms, r.MaxMs, meta, state)
		total += r.Count
		res = append(res, r)
	}
	fmt.Printf("total: %d requisições (%.1f por segundo)\n", total, float64(total)/elapsed.Seconds())
	if c.out != "" {
		b, _ := json.MarshalIndent(map[string]any{"utc": time.Now().UTC(), "elapsed_s": elapsed.Seconds(), "tenants": c.tenants,
			"couriers_per_tenant": c.couriers, "orders_per_hour": c.ordersPerHour, "ops": res}, "", "  ")
		if err := os.WriteFile(c.out, b, 0o600); err != nil {
			return err
		}
	}
	if !allPass {
		fmt.Println("RESULTADO: FAIL")
		return errors.New("meta não atingida")
	}
	fmt.Println("RESULTADO: PASS")
	return nil
}
