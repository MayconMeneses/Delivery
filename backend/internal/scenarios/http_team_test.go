package scenarios

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/couriers"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/ids"
	"github.com/delivery/backend/internal/team"
	"github.com/delivery/backend/internal/tenancy"
)

const teamPassword = "senha-escolhida-456"

// randomPhone: celular fictício no formato gravado (55 + DDD 88 + 9 números).
func randomPhone() string { return fmt.Sprintf("55889%08d", rand.IntN(100_000_000)) }

type teamAPI struct {
	t *testing.T
	c *client
}

func (a teamAPI) send(method, path string, body map[string]any) resp {
	return a.c.do(method, "/api/v1/team"+path, body, ids.New(), nil)
}
func (a teamAPI) member(r resp, status int, what string) team.Member {
	a.t.Helper()
	expect(a.t, r, status, what)
	var m team.Member
	r.json(a.t, &m)
	return m
}
func (a teamAPI) create(role, email, phone string) team.Member {
	a.t.Helper()
	return a.member(a.send("POST", "", map[string]any{"name": "Pessoa " + role, "role": role, "email": email, "phone": phone}), 201, "cadastrar "+role)
}
func (a teamAPI) link(id string) auth.AccessLink {
	a.t.Helper()
	r := a.send("POST", "/"+id+"/access-link", nil)
	expect(a.t, r, 200, "gerar link")
	var l auth.AccessLink
	r.json(a.t, &l)
	return l
}
func (a teamAPI) list() team.Team {
	a.t.Helper()
	r := a.send("GET", "", nil)
	expect(a.t, r, 200, "ver equipe")
	var out team.Team
	r.json(a.t, &out)
	return out
}

func usePassword(c *client, code, password string) resp {
	return c.do("POST", "/api/v1/public/access-link/password", map[string]any{"code": code, "password": password}, "", nil)
}

func TestHTTPTeamAccess(t *testing.T) {
	f := newFixture(t, "equipe")
	srv := newAPI(t, nil)
	login := func(id, pw string) (*client, resp) {
		c := newClient(t, srv)
		return c, c.login(id, pw)
	}
	enter := func(id, pw string) *client {
		t.Helper()
		c, r := login(id, pw)
		expect(t, r, 200, "login "+id)
		return c
	}
	owner := teamAPI{t, enter(f.ownerEmail, testPassword)}
	anon := newClient(t, srv)

	// Primeiro acesso de um entregador só com celular.
	phone := randomPhone()
	m := owner.create("courier", "", "("+phone[2:4]+") "+phone[4:9]+"-"+phone[9:])
	if m.Phone != phone || m.Email != "" || m.Status != "pending" || !m.CanManage {
		t.Fatalf("cadastro: %+v", m)
	}
	if _, r := login(phone, teamPassword); r.status != 401 {
		t.Fatalf("sem senha escolhida ninguém entra: %d", r.status)
	}
	old := owner.link(m.UserID)
	link := owner.link(m.UserID)
	if link.Phone != phone || link.StoreName == "" {
		t.Fatalf("dados do link: %+v", link)
	}
	expect(t, usePassword(anon, old.Code, teamPassword), 404, "link substituído")
	r := anon.do("POST", "/api/v1/public/access-link", map[string]any{"code": link.Code}, "", nil)
	expect(t, r, 200, "abrir o link")
	var view auth.AccessLinkView
	r.json(t, &view)
	if view.Name != m.Name || view.StoreName != link.StoreName || len(view.Logins) != 1 || view.Logins[0] != phone {
		t.Fatalf("página do link: %+v", view)
	}
	expect(t, usePassword(anon, link.Code, "curta"), 422, "senha curta não gasta o link")

	// Dois usos ao mesmo tempo: só um vale.
	var wg sync.WaitGroup
	got := make([]int, 2)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = usePassword(newClient(t, srv), link.Code, fmt.Sprintf("%s-%d", teamPassword, i)).status
		}()
	}
	wg.Wait()
	if got[0]+got[1] != 204+404 {
		t.Fatalf("uso simultâneo do link: %v", got)
	}
	pw := teamPassword + "-0"
	if got[1] == 204 {
		pw = teamPassword + "-1"
	}
	expect(t, usePassword(anon, link.Code, "outra-senha-qualquer"), 404, "link já usado")

	// O mesmo celular, escrito de qualquer jeito.
	courier := enter(phone, pw)
	for _, s := range []string{phone[2:], "+55 " + phone[2:4] + " " + phone[4:9] + "-" + phone[9:], "0" + phone[2:]} {
		enter(s, pw)
	}
	expect(t, courier.do("GET", "/api/v1/courier/me", nil, "", nil), 200, "cadastro de entregador criado junto")

	// Senha esquecida: o link novo derruba as sessões abertas.
	forgot := owner.link(m.UserID)
	expect(t, courier.do("GET", "/api/v1/me", nil, "", nil), 200, "gerar o link não derruba ninguém")
	expect(t, usePassword(anon, forgot.Code, teamPassword), 204, "trocar pelo link")
	expect(t, courier.do("GET", "/api/v1/me", nil, "", nil), 401, "sessão antiga depois da troca")
	if _, r := login(phone, pw); r.status != 401 {
		t.Fatalf("senha antiga ainda entra: %d", r.status)
	}
	courier = enter(phone, teamPassword)

	// Desativar com entrega em aberto é recusado; sem ela, derruba na hora.
	var c couriers.Courier
	var o orders.Order
	must(t, f, func(ctx context.Context, tx pgx.Tx) (err error) {
		if c, err = couriers.GetByUser(ctx, tx, m.UserID); err != nil {
			return err
		}
		if c, err = couriers.SetStatus(ctx, tx, f.ownerID, c.ID, "available"); err != nil {
			return err
		}
		o, err = newOrder(ctx, tx, f, f.address.ID)
		return err
	})
	m = findMember(t, owner.list(), m.UserID)
	act := func(name string, m team.Member) resp {
		return owner.send("POST", "/"+m.UserID+"/"+name, map[string]any{"expected_version": m.Version})
	}
	expect(t, owner.c.do("POST", "/api/v1/deliveries/"+o.DeliveryID+"/assign", map[string]any{"courier_id": c.ID, "expected_version": 1}, ids.New(), nil), 200, "atribuir")
	expect(t, act("deactivate", m), 409, "desativar com entrega em aberto")
	expect(t, courier.do("GET", "/api/v1/me", nil, "", nil), 200, "a recusa não derruba a sessão")
	expect(t, owner.c.do("POST", "/api/v1/deliveries/"+o.DeliveryID+"/assign", map[string]any{"courier_id": f.courierA.ID, "expected_version": 2}, ids.New(), nil), 200, "passar para outro")
	pending := owner.link(m.UserID)
	off := owner.member(act("deactivate", m), 200, "desativar")
	if off.Status != "inactive" || off.Version != m.Version+1 {
		t.Fatalf("desativado: %+v", off)
	}
	expect(t, courier.do("GET", "/api/v1/me", nil, "", nil), 401, "sessão de quem foi desativado")
	if _, r := login(phone, teamPassword); r.status != 401 {
		t.Fatalf("desativado ainda entra: %d", r.status)
	}
	expect(t, usePassword(anon, pending.Code, teamPassword), 404, "link de quem foi desativado")
	expect(t, owner.send("POST", "/"+m.UserID+"/access-link", nil), 409, "gerar link para desativado")
	expect(t, act("deactivate", m), 409, "versão antiga")
	expect(t, owner.c.do("POST", "/api/v1/couriers/"+c.ID+"/status", map[string]any{"status": "available"}, ids.New(), nil), 409, "pôr na fila quem não tem acesso")
	on := owner.member(act("reactivate", off), 200, "reativar")
	if on.Status != "active" {
		t.Fatalf("reativado: %+v", on)
	}
	expect(t, courier.do("GET", "/api/v1/me", nil, "", nil), 401, "reativar não ressuscita a sessão")
	courier = enter(phone, teamPassword)

	// Contato novo: entra com ele, não com o antigo, e o link pendente cai.
	pending = owner.link(m.UserID)
	email, newPhone := "novo-"+ids.New()[:8]+"@teste.invalid", randomPhone()
	upd := func(a teamAPI, id string, version int32, role, email, phone string) resp {
		return a.send("PUT", "/"+id, map[string]any{"name": "Nome Novo", "role": role, "email": email, "phone": phone, "expected_version": version})
	}
	on = owner.member(upd(owner, m.UserID, on.Version, "courier", strings.ToUpper(email), newPhone), 200, "trocar contato")
	expect(t, usePassword(anon, pending.Code, teamPassword), 404, "link mandado para o contato antigo")
	expect(t, courier.do("GET", "/api/v1/me", nil, "", nil), 200, "trocar contato não derruba a sessão")
	enter(newPhone, teamPassword)
	enter(email, teamPassword)
	if _, r := login(phone, teamPassword); r.status != 401 {
		t.Fatalf("celular antigo ainda entra: %d", r.status)
	}
	// Perfil novo: entra de novo, sai da fila de entregas.
	on = owner.member(upd(owner, m.UserID, on.Version, "attendant", email, newPhone), 200, "trocar perfil")
	expect(t, courier.do("GET", "/api/v1/me", nil, "", nil), 401, "sessão do perfil antigo")
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		c, err := couriers.Get(ctx, tx, c.ID)
		if err == nil && (c.Status != "inactive" || c.Name != "Nome Novo") {
			t.Fatalf("entregador que virou atendente: %+v", c)
		}
		return err
	})
	on = owner.member(upd(owner, m.UserID, on.Version, "courier", email, newPhone), 200, "voltar a entregador")

	// Entregador que já existia sem login passa a ter um, sem duplicar o cadastro.
	must(t, f, func(ctx context.Context, tx pgx.Tx) (err error) {
		c, err = couriers.Create(ctx, tx, f.ownerID, couriers.CreateInput{Name: "Já Cadastrado"})
		return err
	})
	if l := owner.list().Unlinked; len(l) != 1 || l[0].ID != c.ID {
		t.Fatalf("entregadores sem login: %+v", l)
	}
	linkCourier := func() resp {
		return owner.send("POST", "", map[string]any{"name": "Já Cadastrado", "role": "courier", "phone": randomPhone(), "courier_id": c.ID})
	}
	expect(t, linkCourier(), 201, "dar login a entregador existente")
	expect(t, linkCourier(), 409, "dar segundo login ao mesmo entregador")
	if l := owner.list().Unlinked; len(l) != 0 {
		t.Fatalf("ainda sem login: %+v", l)
	}

	// Entradas inválidas e contato repetido.
	for what, body := range map[string]map[string]any{
		"sem contato":     {"name": "X", "role": "attendant"},
		"e-mail inválido": {"name": "X", "role": "attendant", "email": "sem-arroba"},
		"telefone fixo":   {"name": "X", "role": "attendant", "phone": "8833334444"},
		"sem nome":        {"name": " ", "role": "attendant", "phone": randomPhone()},
	} {
		expect(t, owner.send("POST", "", body), 422, what)
	}
	expect(t, owner.send("POST", "", map[string]any{"name": "X", "role": "attendant", "phone": newPhone}), 409, "celular repetido")
	expect(t, upd(owner, on.UserID, on.Version, "courier", f.courierEmailA, newPhone), 409, "trocar para e-mail de outra pessoa")

	// O código não fica em lugar nenhum do banco, nem na resposta guardada para reenvio.
	last := owner.link(on.UserID)
	must(t, f, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM app.idempotency_keys k WHERE k::text LIKE '%' || $1 || '%')
			     + (SELECT count(*) FROM app.audit_log a WHERE a::text LIKE '%' || $1 || '%')
			     + (SELECT count(*) FROM app.access_links l WHERE l::text LIKE '%' || $1 || '%')`, last.Code).Scan(&n)
		if err == nil && n != 0 {
			t.Fatalf("o código do link aparece %d vezes no banco", n)
		}
		return err
	})
	// Vencido: a mesma resposta de link que não existe.
	operatorTx(t, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, f.tenantID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE app.access_links SET created_at = now() - interval '25 hours', expires_at = now() - interval '1 hour'
			WHERE code_hash = $1`, auth.HashToken(last.Code))
		return err
	})
	expect(t, usePassword(anon, last.Code, teamPassword), 404, "link vencido")
}

func findMember(t *testing.T, tm team.Team, id string) team.Member {
	t.Helper()
	for _, m := range tm.Members {
		if m.UserID == id {
			return m
		}
	}
	t.Fatalf("pessoa %s fora da lista", id)
	return team.Member{}
}

// Quem mexe em quem, em todas as rotas. Ninguém mexe em proprietário nem em si mesmo.
func TestHTTPTeamHierarchy(t *testing.T) {
	f, other := newFixture(t, "hierarquia"), newFixture(t, "hierarquia-outra")
	srv := newAPI(t, nil)
	enter := func(email string) teamAPI {
		c := newClient(t, srv)
		expect(t, c.login(email, testPassword), 200, "login "+email)
		return teamAPI{t, c}
	}
	staff := map[string]string{"owner": f.ownerEmail}
	for _, role := range []string{"manager", "dispatcher", "attendant", "courier", "auditor"} {
		staff[role] = addStaff(t, f, role)
	}
	staff["other-manager"] = addStaff(t, f, "manager")
	owner, manager, stranger := enter(staff["owner"]), enter(staff["manager"]), enter(other.ownerEmail)
	byEmail := map[string]team.Member{}
	for _, m := range owner.list().Members {
		byEmail[m.Email] = m
	}

	// Tudo o que se pode tentar contra uma pessoa; nenhuma tentativa pode ter efeito quando recusada.
	attempts := func(a teamAPI, m team.Member) map[string]int {
		v := m.Version
		return map[string]int{
			"link":        a.send("POST", "/"+m.UserID+"/access-link", nil).status,
			"contato":     a.send("PUT", "/"+m.UserID, map[string]any{"name": "Invasor", "role": m.Role, "phone": randomPhone(), "expected_version": v}).status,
			"desativar":   a.send("POST", "/"+m.UserID+"/deactivate", map[string]any{"expected_version": v}).status,
			"reativar":    a.send("POST", "/"+m.UserID+"/reactivate", map[string]any{"expected_version": v}).status,
			"desconectar": a.c.do("POST", "/api/v1/users/"+m.UserID+"/sessions/revoke", map[string]any{"reason": "teste"}, "", nil).status,
		}
	}
	refuse := func(who string, a teamAPI, target string, want int) {
		t.Helper()
		for what, status := range attempts(a, byEmail[staff[target]]) {
			if status != want {
				t.Errorf("%s contra %s, %s: esperava %d, veio %d", who, target, what, want, status)
			}
		}
	}
	for _, target := range []string{"owner", "other-manager", "auditor"} {
		refuse("gerente", manager, target, 403)
	}
	// Contra si mesmo só vale encerrar as próprias sessões, que já existia.
	self := byEmail[staff["manager"]]
	for what, r := range map[string]resp{
		"link":       manager.send("POST", "/"+self.UserID+"/access-link", nil),
		"virar dono": manager.send("PUT", "/"+self.UserID, map[string]any{"name": "Eu", "role": "owner", "email": self.Email, "expected_version": 1}),
		"desativar":  owner.send("POST", "/"+byEmail[staff["owner"]].UserID+"/deactivate", map[string]any{"expected_version": 1}),
	} {
		expect(t, r, 403, "contra si mesmo: "+what)
	}
	for _, role := range []string{"dispatcher", "attendant", "courier", "auditor"} {
		refuse(role, enter(staff[role]), "other-manager", 403)
	}
	for _, target := range []string{"attendant", "manager"} {
		refuse("outra loja", stranger, target, 404)
	}

	// Perfil novo: o gerente não cria nem promove acima do que pode.
	create := func(a teamAPI, role string) int {
		return a.send("POST", "", map[string]any{"name": "Novo", "role": role, "phone": randomPhone()}).status
	}
	for role, want := range map[string][2]int{ // dono, gerente
		"owner": {403, 403}, "manager": {201, 403}, "auditor": {201, 403}, "dispatcher": {201, 201},
		"attendant": {201, 201}, "courier": {201, 201}, "inventado": {403, 403},
	} {
		if d, g := create(owner, role), create(manager, role); d != want[0] || g != want[1] {
			t.Errorf("criar %s: dono %d, gerente %d; esperava %v", role, d, g, want)
		}
	}
	att := byEmail[staff["attendant"]]
	for _, role := range []string{"manager", "owner", "auditor"} {
		r := manager.send("PUT", "/"+att.UserID, map[string]any{"name": att.Name, "role": role, "email": att.Email, "expected_version": att.Version})
		expect(t, r, 403, "gerente promovendo a "+role)
	}
	if got := strings.Join(manager.list().Roles, " "); got != "attendant courier dispatcher" {
		t.Errorf("perfis que o gerente pode dar: %s", got)
	}
	for _, m := range manager.list().Members {
		if want := m.Role == "attendant" || m.Role == "courier" || m.Role == "dispatcher"; m.CanManage != want {
			t.Errorf("gerente mexe em %s: %v", m.Role, m.CanManage)
		}
	}

	// Nada do que foi recusado mudou alguém.
	for _, m := range owner.list().Members {
		if b, ok := byEmail[m.Email]; ok && b != m {
			t.Errorf("mudou sem permissão: %+v -> %+v", b, m)
		}
	}
}

// Quem trabalha em duas lojas: nenhuma delas pode tomar a conta que vale na outra.
func TestHTTPTeamSharedIdentity(t *testing.T) {
	a, b := newFixture(t, "loja-a"), newFixture(t, "loja-b")
	srv := newAPI(t, nil)
	enter := func(email string) teamAPI {
		c := newClient(t, srv)
		expect(t, c.login(email, testPassword), 200, "login "+email)
		return teamAPI{t, c}
	}
	ownerA, ownerB := enter(a.ownerEmail), enter(b.ownerEmail)
	email := addStaff(t, a, "attendant")
	var id string
	for _, m := range ownerA.list().Members {
		if m.Email == email {
			id = m.UserID
		}
	}
	link := ownerA.link(id) // gerado quando a pessoa ainda era só da loja A

	r := ownerB.send("POST", "", map[string]any{"name": "X", "role": "attendant", "email": email})
	expect(t, r, 409, "cadastrar em B quem já tem login em A")
	if strings.Contains(string(r.body), "loja-a") {
		t.Fatalf("a recusa conta onde a pessoa trabalha: %s", r.body)
	}

	// Vínculo nas duas lojas (hoje só o operador faz).
	must(t, b, func(ctx context.Context, tx pgx.Tx) error {
		return tenancy.AddMember(ctx, tx, b.ownerID, id, "attendant")
	})
	expect(t, usePassword(newClient(t, srv), link.Code, teamPassword), 409, "link antigo de quem agora está em duas lojas")
	for who, o := range map[string]teamAPI{"A": ownerA, "B": ownerB} {
		expect(t, o.send("POST", "/"+id+"/access-link", nil), 409, "loja "+who+" gerando link")
		expect(t, o.send("PUT", "/"+id, map[string]any{"name": "X", "role": "attendant", "phone": randomPhone(), "expected_version": 1}), 409, "loja "+who+" trocando contato")
	}
	// Tirar o acesso só na própria loja continua valendo, e não afeta a outra.
	expect(t, ownerB.send("POST", "/"+id+"/deactivate", map[string]any{"expected_version": 1}), 200, "B desativa")
	if m := findMember(t, ownerA.list(), id); m.Status != "active" {
		t.Fatalf("B desativou a pessoa em A: %+v", m)
	}
	c := newClient(t, srv)
	expect(t, c.login(email, testPassword), 200, "a pessoa segue entrando em A com a senha dela")
}
