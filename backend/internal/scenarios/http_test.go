package scenarios

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/pb33f/libopenapi"
	validator "github.com/pb33f/libopenapi-validator"

	"github.com/delivery/backend/api"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/httpapi"
	"github.com/delivery/backend/internal/lai"
)

func newAPI(t *testing.T, svc *auth.Service) *httptest.Server {
	t.Helper()
	return newAPIWith(t, svc, nil)
}

func newAPIWith(t *testing.T, svc *auth.Service, geocoder lai.Provider) *httptest.Server {
	t.Helper()
	if svc == nil {
		svc = auth.New(appPool)
	}
	// Todos os testes HTTP saem de 127.0.0.1; o limite por IP é testado em auth_test.go.
	svc.IPLimit, svc.LinkLimit = 1_000_000, 1_000_000
	srv := httptest.NewServer(httpapi.New(httpapi.Config{
		Auth: svc, AllowedOrigins: map[string]bool{"http://painel.teste": true},
		Health: appPool.Ping, OpenAPI: api.OpenAPI, Geocoder: geocoder,
	}))
	t.Cleanup(srv.Close)
	return srv
}

var (
	contractOnce sync.Once
	contract     validator.Validator
)

// contractValidator valida cada resposta real contra api/openapi.yaml.
func contractValidator(t *testing.T) validator.Validator {
	contractOnce.Do(func() {
		doc, err := libopenapi.NewDocument(api.OpenAPI)
		if err != nil {
			t.Fatalf("contrato: %v", err)
		}
		v, errs := validator.NewValidator(doc)
		if len(errs) > 0 {
			t.Fatalf("contrato: %v", errs)
		}
		contract = v
	})
	return contract
}

type client struct {
	t    *testing.T
	base string
	c    *http.Client
}

func newClient(t *testing.T, srv *httptest.Server) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: srv.URL, c: &http.Client{Jar: jar}}
}

type resp struct {
	status int
	h      http.Header
	body   []byte
}

func (r resp) json(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("resposta não é JSON (%d): %s", r.status, r.body)
	}
}

func (r resp) code(t *testing.T) string {
	var p struct {
		Code string `json:"code"`
	}
	r.json(t, &p)
	return p.Code
}

// do envia a requisição. headers nil = cabeçalho CSRF padrão; idem "" = sem chave.
func (c *client) do(method, path string, body any, idem string, headers map[string]string) resp {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if headers == nil {
		headers = map[string]string{"X-CSRF-Protection": "1"}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	res.Body = io.NopCloser(bytes.NewReader(b))
	if ok, errs := contractValidator(c.t).ValidateHttpResponse(req, res); !ok {
		for _, e := range errs {
			c.t.Errorf("resposta fora do contrato: %s %s -> %d: %s %s", method, path, res.StatusCode, e.Message, e.Reason)
		}
	}
	return resp{res.StatusCode, res.Header, b}
}

func (c *client) login(email, password string) resp {
	return c.do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": password}, "", nil)
}

func expect(t *testing.T, r resp, status int, what string) {
	t.Helper()
	if r.status != status {
		t.Fatalf("%s: esperava %d, veio %d: %s", what, status, r.status, r.body)
	}
}

func TestHTTPAuthCSRFAndHeaders(t *testing.T) {
	f := newFixture(t, "http-auth")
	srv := newAPI(t, nil)
	c := newClient(t, srv)

	r := c.do("GET", "/api/v1/me", nil, "", nil)
	expect(t, r, 401, "sem sessão")
	if !strings.HasPrefix(r.h.Get("Content-Type"), "application/problem+json") || r.code(t) != "unauthenticated" {
		t.Fatalf("erro fora do formato RFC 9457: %s %s", r.h.Get("Content-Type"), r.body)
	}
	if r.h.Get("X-Content-Type-Options") != "nosniff" || r.h.Get("Cache-Control") != "no-store" {
		t.Fatalf("cabeçalhos de segurança ausentes: %v", r.h)
	}

	body := map[string]string{"email": f.ownerEmail, "password": testPassword}
	r = c.do("POST", "/api/v1/auth/login", body, "", map[string]string{})
	expect(t, r, 403, "login sem cabeçalho CSRF")
	r = c.do("POST", "/api/v1/auth/login", body, "", map[string]string{"X-CSRF-Protection": "1", "Origin": "https://malicioso.invalid"})
	expect(t, r, 403, "login de origem não permitida")
	if r.code(t) != "csrf" {
		t.Fatalf("código esperado csrf: %s", r.body)
	}

	r = c.do("POST", "/api/v1/auth/login", body, "", map[string]string{"X-CSRF-Protection": "1", "Origin": "http://painel.teste"})
	expect(t, r, 200, "login válido")
	sc := r.h.Get("Set-Cookie")
	if !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Strict") {
		t.Fatalf("cookie sem HttpOnly/SameSite=Strict: %s", sc)
	}
	var me struct {
		Role        string   `json:"role"`
		TenantID    string   `json:"tenant_id"`
		Permissions []string `json:"permissions"`
	}
	r = c.do("GET", "/api/v1/me", nil, "", nil)
	expect(t, r, 200, "me")
	r.json(t, &me)
	if me.Role != "owner" || me.TenantID != f.tenantID || len(me.Permissions) == 0 {
		t.Fatalf("me inesperado: %+v", me)
	}

	expect(t, c.do("POST", "/api/v1/auth/logout", nil, "", nil), 204, "logout")
	expect(t, c.do("GET", "/api/v1/me", nil, "", nil), 401, "me após logout")

	t.Run("limite de tentativas devolve 429 com Retry-After", func(t *testing.T) {
		svc := auth.New(appPool)
		svc.EmailLimit = 2
		c := newClient(t, newAPI(t, svc))
		for i := 0; i < 2; i++ {
			expect(t, c.login(f.ownerEmail, "senha-errada-000"), 401, "senha errada")
		}
		r := c.login(f.ownerEmail, testPassword)
		expect(t, r, 429, "terceira tentativa")
		if r.h.Get("Retry-After") == "" {
			t.Fatal("429 sem Retry-After")
		}
	})
}

func TestHTTPPilotFlow(t *testing.T) {
	f := newFixture(t, "http-piloto")
	other := newFixture(t, "http-outro")
	srv := newAPI(t, nil)
	owner := newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login do dono")

	// Cadastro: sem chave de idempotência é recusado.
	cust := map[string]string{"name": "Cliente HTTP", "phone": "11988887777"}
	expect(t, owner.do("POST", "/api/v1/customers", cust, "", nil), 400, "comando sem Idempotency-Key")
	r := owner.do("POST", "/api/v1/customers", map[string]any{"name": "x", "campo_extra": 1}, "cust-extra-0001", nil)
	expect(t, r, 422, "campo desconhecido")
	r = owner.do("POST", "/api/v1/customers", cust, "cust-http-0001", nil)
	expect(t, r, 201, "criar cliente")
	var c struct{ ID string }
	r.json(t, &c)

	r = owner.do("POST", "/api/v1/customers/"+c.ID+"/addresses", map[string]any{
		"street": "Rua Fictícia", "number": "200", "city": "São Paulo", "state": "SP",
		"lat": -23.551, "lng": -46.634, "location_confirmed": true,
	}, "addr-http-0001", nil)
	expect(t, r, 201, "criar endereço")
	var a struct{ ID string }
	r.json(t, &a)
	// Edição com versão; versão antiga gera conflito.
	r = owner.do("PUT", "/api/v1/customers/"+c.ID, map[string]any{"name": "Cliente HTTP Editado", "phone": "11988887777", "expected_version": 1}, "", nil)
	expect(t, r, 200, "editar cliente")
	expect(t, owner.do("PUT", "/api/v1/customers/"+c.ID, map[string]any{"name": "Outro", "expected_version": 1}, "", nil), 409, "editar com versão antiga")
	r = owner.do("GET", "/api/v1/customers?q=100%25", nil, "", nil)
	expect(t, r, 200, "busca com curinga digitado")
	if strings.Contains(string(r.body), c.ID) {
		t.Fatalf("'%%' digitado na busca virou curinga: %s", r.body)
	}
	r = owner.do("GET", "/api/v1/customers/"+c.ID+"/addresses", nil, "", nil)
	expect(t, r, 200, "listar endereços")
	if !strings.Contains(string(r.body), a.ID) {
		t.Fatalf("endereço criado ausente da lista: %s", r.body)
	}
	expect(t, owner.do("GET", "/api/v1/customers/"+other.customer.ID+"/addresses", nil, "", nil), 404, "endereços de cliente de outro tenant")

	r = owner.do("POST", "/api/v1/orders", map[string]any{
		"customer_id": c.ID, "address_id": a.ID, "delivery_fee_cents": 700, "payment_method": "cash",
		"items": []map[string]any{{"description": "Pizza", "quantity": 1, "unit_price_cents": 4590}},
	}, "order-http-0001", nil)
	expect(t, r, 201, "criar pedido")
	var o struct {
		ID         string `json:"id"`
		TotalCents int64  `json:"total_cents"`
		Version    int32  `json:"version"`
		DeliveryID string `json:"delivery_id"`
		Status     string `json:"status"`
	}
	r.json(t, &o)
	if o.TotalCents != 5290 || o.DeliveryID == "" {
		t.Fatalf("pedido inesperado: %+v", o)
	}

	r = owner.do("GET", "/api/v1/orders", nil, "", nil)
	expect(t, r, 200, "painel")
	if !strings.Contains(string(r.body), o.ID) || !strings.Contains(string(r.body), `"delivery_status":"pending"`) ||
		!strings.Contains(string(r.body), `"customer_name":"Cliente HTTP Editado"`) {
		t.Fatalf("painel sem o pedido pendente: %s", r.body)
	}

	// Atribuição idempotente e concorrência por versão.
	assign := map[string]any{"courier_id": f.courierA.ID, "expected_version": 1}
	first := owner.do("POST", "/api/v1/deliveries/"+o.DeliveryID+"/assign", assign, "assign-http-0001", nil)
	expect(t, first, 200, "atribuir")
	again := owner.do("POST", "/api/v1/deliveries/"+o.DeliveryID+"/assign", assign, "assign-http-0001", nil)
	expect(t, again, 200, "reenvio da atribuição")
	if again.h.Get("Idempotent-Replayed") != "true" || !bytes.Equal(first.body, again.body) {
		t.Fatalf("reenvio não devolveu a resposta original: %s x %s", first.body, again.body)
	}
	r = owner.do("POST", "/api/v1/deliveries/"+o.DeliveryID+"/assign",
		map[string]any{"courier_id": f.courierB.ID, "expected_version": 1}, "assign-http-0001", nil)
	expect(t, r, 422, "mesma chave com outro corpo")
	r = owner.do("POST", "/api/v1/deliveries/"+o.DeliveryID+"/assign",
		map[string]any{"courier_id": f.courierB.ID, "expected_version": 1}, "assign-http-0002", nil)
	expect(t, r, 409, "versão desatualizada")

	r = owner.do("POST", "/api/v1/orders/"+o.ID+"/advance", map[string]any{"to": "ready", "expected_version": o.Version}, "ready-http-0001", nil)
	expect(t, r, 200, "pedido pronto")

	// Entregador: vê só as próprias tarefas e não acessa funções de despacho.
	courier := newClient(t, srv)
	expect(t, courier.login(f.courierEmailA, testPassword), 200, "login do entregador")
	r = courier.do("GET", "/api/v1/courier/me", nil, "", nil)
	expect(t, r, 200, "cadastro do próprio entregador")
	if !strings.Contains(string(r.body), f.courierA.ID) {
		t.Fatalf("courier/me devolveu outro entregador: %s", r.body)
	}
	expect(t, owner.do("GET", "/api/v1/courier/me", nil, "", nil), 404, "dono sem cadastro de entregador")
	r = courier.do("GET", "/api/v1/courier/tasks", nil, "", nil)
	expect(t, r, 200, "tarefas")
	var tasks []struct {
		Delivery struct {
			ID      string `json:"id"`
			Version int32  `json:"version"`
		} `json:"delivery"`
		Address struct {
			Street string `json:"street"`
		} `json:"address"`
		TotalCents int64 `json:"total_cents"`
	}
	r.json(t, &tasks)
	if len(tasks) != 1 || tasks[0].Delivery.ID != o.DeliveryID || tasks[0].Address.Street != "Rua Fictícia" || tasks[0].TotalCents != 5290 {
		t.Fatalf("tarefas inesperadas: %s", r.body)
	}
	expect(t, courier.do("GET", "/api/v1/orders", nil, "", nil), 403, "entregador no painel")
	expect(t, courier.do("POST", "/api/v1/orders/"+o.ID+"/cancel", map[string]any{"reason": "x", "expected_version": 1}, "cancel-courier-01", nil), 403, "entregador cancelando")
	expect(t, courier.do("POST", "/api/v1/couriers/"+f.courierB.ID+"/status", map[string]any{"status": "offline"}, "status-other-0001", nil), 403, "status de outro entregador")

	v := tasks[0].Delivery.Version
	for i, step := range []string{"pickup", "depart", "complete"} {
		r = courier.do("POST", "/api/v1/deliveries/"+o.DeliveryID+"/"+step, map[string]any{"expected_version": v}, "step-http-000"+string(rune('1'+i)), nil)
		expect(t, r, 200, step)
		var d struct {
			Version int32 `json:"version"`
		}
		r.json(t, &d)
		v = d.Version
	}
	expect(t, courier.do("POST", "/api/v1/couriers/"+f.courierA.ID+"/status", map[string]any{"status": "offline"}, "status-own-00001", nil), 200, "própria situação")

	r = owner.do("GET", "/api/v1/orders/"+o.ID, nil, "", nil)
	expect(t, r, 200, "pedido final")
	r.json(t, &o)
	if o.Status != "delivered" {
		t.Fatalf("pedido deveria estar entregue: %s", r.body)
	}

	// Arquivar endereço: some da lista; o pedido entregue mantém a cópia.
	r = owner.do("POST", "/api/v1/addresses/"+a.ID+"/archive", map[string]any{"expected_version": 1}, "archive-http-0001", nil)
	expect(t, r, 200, "arquivar endereço")
	expect(t, owner.do("POST", "/api/v1/addresses/"+a.ID+"/archive", map[string]any{"expected_version": 1}, "archive-http-0002", nil), 409, "arquivar de novo")
	r = owner.do("GET", "/api/v1/customers/"+c.ID+"/addresses", nil, "", nil)
	expect(t, r, 200, "endereços após arquivar")
	if strings.Contains(string(r.body), a.ID) {
		t.Fatalf("endereço arquivado continua na lista: %s", r.body)
	}
	r = owner.do("GET", "/api/v1/orders/"+o.ID, nil, "", nil)
	if !strings.Contains(string(r.body), `"street":"Rua Fictícia"`) {
		t.Fatalf("pedido perdeu a cópia do endereço: %s", r.body)
	}

	// Outro tenant: o ID existe, mas para este tenant não.
	expect(t, owner.do("GET", "/api/v1/orders/"+other.order.ID, nil, "", nil), 404, "pedido de outro tenant")
	expect(t, owner.do("GET", "/api/v1/deliveries/"+other.order.DeliveryID, nil, "", nil), 404, "entrega de outro tenant")
}

// O contrato OpenAPI e as rotas registradas precisam ser o mesmo conjunto.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	_ = newAPI(t, nil) // registra as rotas
	spec := map[string]bool{}
	path := ""
	sc := bufio.NewScanner(bytes.NewReader(api.OpenAPI))
	inPaths := false
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "paths:":
			inPaths = true
		case inPaths && len(line) > 0 && line[0] != ' ':
			inPaths = false
		case inPaths && strings.HasPrefix(line, "  /"):
			path = strings.TrimSuffix(strings.TrimSpace(line), ":")
		case inPaths && strings.HasPrefix(line, "    ") && !strings.HasPrefix(line, "     "):
			m := strings.TrimSuffix(strings.TrimSpace(line), ":")
			switch m {
			case "get", "post", "put", "patch", "delete":
				spec[strings.ToUpper(m)+" "+path] = true
			}
		}
	}
	code := map[string]bool{}
	for _, r := range httpapi.Routes {
		code[r.Method+" "+r.Path] = true
	}
	var missing, extra []string
	for k := range code {
		if !spec[k] {
			missing = append(missing, k)
		}
	}
	for k := range spec {
		if !code[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 || len(code) < 20 {
		t.Fatalf("contrato e código divergem. Sem documentação: %v. Documentadas sem rota: %v. Rotas: %d", missing, extra, len(code))
	}
}
