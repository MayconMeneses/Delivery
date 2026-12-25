package scenarios

import (
	"strings"
	"testing"

	"github.com/delivery/backend/internal/httpapi"
	"github.com/delivery/backend/internal/platform/ids"
)

// Rotas abertas sem sessão. Qualquer outra rota nova precisa exigir sessão.
var publicRoutes = map[string]bool{
	"GET /healthz":                     true,
	"GET /api/v1/openapi.yaml":         true,
	"POST /api/v1/auth/login":          true,
	"POST /api/v1/public/order-status": true, // link do cliente (D-12): só com o código do link
	// Link de acesso da equipe (D-14): só com o código do link.
	"POST /api/v1/public/access-link":          true,
	"POST /api/v1/public/access-link/password": true,
}

// Rotas que o entregador pode usar (o resto deve responder 403 para ele).
var courierRoutes = map[string]bool{
	"GET /api/v1/me":                               true,
	"POST /api/v1/auth/logout":                     true,
	"POST /api/v1/auth/password":                   true, // só a própria senha
	"POST /api/v1/sessions/{id}/revoke":            true, // só as próprias sessões (testado em auth)
	"GET /api/v1/courier/tasks":                    true,
	"GET /api/v1/courier/me":                       true,
	"GET /api/v1/courier/cash":                     true,
	"GET /api/v1/courier/pay":                      true,
	"GET /api/v1/courier/route-notice":             true,
	"POST /api/v1/courier/routes/{id}/acknowledge": true,
	"GET /api/v1/courier/tracking":                 true,
	"POST /api/v1/courier/positions":               true,
	"GET /api/v1/courier/positions":                true,
	"POST /api/v1/deliveries/{id}/pickup":          true,
	"POST /api/v1/deliveries/{id}/depart":          true,
	"POST /api/v1/deliveries/{id}/complete":        true,
	"POST /api/v1/deliveries/{id}/fail":            true,
	"POST /api/v1/deliveries/{id}/location":        true,
	"POST /api/v1/couriers/{id}/status":            true, // só o próprio status (CouriersOwnStatus)
	"GET /api/v1/deliveries/{id}":                  true, // só a entrega dele; a de outro responde 404
}

// Escritas que o auditor pode fazer: só encerrar a própria sessão e trocar a própria senha.
var auditorWrites = map[string]bool{
	"POST /api/v1/auth/logout":          true,
	"POST /api/v1/auth/password":        true,
	"POST /api/v1/sessions/{id}/revoke": true,
}

func routePath(p string) string {
	// Qualquer {param} vira um ID que não existe: a autorização vem antes da busca.
	for {
		i := strings.Index(p, "{")
		if i < 0 {
			return p
		}
		j := strings.Index(p[i:], "}")
		p = p[:i] + ids.New() + p[i+j+1:]
	}
}

// Toda rota registrada, inclusive as que forem criadas depois, passa por estas três regras:
// sem sessão → 401; entregador fora da sua lista → 403; auditor não escreve → 403.
func TestEveryRouteRequiresSessionAndRole(t *testing.T) {
	f := newFixture(t, "rotas-authz")
	srv := newTrackingAPI(t, true)

	anon := newClient(t, srv)
	courier := newClient(t, srv)
	expect(t, courier.login(f.courierEmailA, testPassword), 200, "login do entregador")
	aud := newClient(t, srv)
	expect(t, aud.login(addStaff(t, f, "auditor"), testPassword), 200, "login do auditor")

	if len(httpapi.Routes) < 60 {
		t.Fatalf("poucas rotas registradas (%d): o teste não está vendo a API inteira", len(httpapi.Routes))
	}
	for _, r := range httpapi.Routes {
		key := r.Method + " " + r.Path
		if r.Path == "/api/v1/events" { // WebSocket: origem e sessão testadas em http_live_test.go
			continue
		}
		var body any
		if r.Method != "GET" {
			body = map[string]any{}
		}
		path := routePath(r.Path)

		got := anon.do(r.Method, path, body, ids.New(), nil)
		if publicRoutes[key] {
			if got.status >= 500 {
				t.Errorf("%s pública sem sessão: erro %d: %s", key, got.status, got.body)
			}
		} else if got.status != 401 {
			t.Errorf("%s sem sessão: esperava 401, veio %d: %s", key, got.status, got.body)
		}
		if publicRoutes[key] || key == "POST /api/v1/auth/logout" {
			continue // logout encerraria a sessão usada no resto do teste
		}

		got = courier.do(r.Method, path, body, ids.New(), nil)
		if courierRoutes[key] && got.status == 403 && got.code(t) == "forbidden" {
			t.Errorf("%s: entregador deveria poder usar, veio 403: %s", key, got.body)
		}
		if !courierRoutes[key] && got.status != 403 {
			t.Errorf("%s com sessão de entregador: esperava 403, veio %d: %s", key, got.status, got.body)
		}

		if r.Method != "GET" && !auditorWrites[key] {
			got = aud.do(r.Method, path, body, ids.New(), nil)
			if got.status != 403 {
				t.Errorf("%s com sessão de auditor: esperava 403, veio %d: %s", key, got.status, got.body)
			}
		}
	}
}

// Caractere nulo (achado pelo ZAP em 2026-12-19): o banco recusa em texto e a API respondia 500.
// Agora é 422 na busca, no corpo JSON e em qualquer rota.
func TestNULCharacterRejected(t *testing.T) {
	f := newFixture(t, "nul")
	owner := newClient(t, newAPI(t, nil))
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login do dono")
	for _, p := range []string{"/api/v1/customers?q=%00", "/api/v1/customers?q=a%00b", "/api/v1/lai/search?q=rua%00x", "/api/v1/orders?x%00=1"} {
		expect(t, owner.do("GET", p, nil, "", nil), 422, "GET "+p)
	}
	r := owner.do("POST", "/api/v1/customers", map[string]any{"name": "a\x00b", "phone": "88999990000"}, ids.New(), nil)
	expect(t, r, 422, "cliente com nome contendo caractere nulo")
	r = owner.do("POST", "/api/v1/customers", map[string]any{"name": "Cliente sem nulo", "phone": "88999990000"}, ids.New(), nil)
	expect(t, r, 201, "cliente normal continua aceito")
}
