package access

import (
	"strings"
	"testing"
)

func TestUnknownRoleDeniedEverything(t *testing.T) {
	for _, a := range AllActions {
		if Can("superadmin", a) || Can("", a) {
			t.Fatalf("perfil desconhecido com permissão %s", a)
		}
	}
}

func TestOwnerHasEverythingAndEveryRoleManagesOwnSessions(t *testing.T) {
	for _, a := range AllActions {
		if !Can("owner", a) {
			t.Errorf("proprietário sem %s", a)
		}
	}
	for _, r := range Roles() {
		if !Can(r, SessionsSelf) {
			t.Errorf("%s não consegue encerrar a própria sessão", r)
		}
	}
}

func TestCourierIsRestrictedToOwnOperations(t *testing.T) {
	allowed := map[Action]bool{DeliveriesCourierOps: true, CouriersOwnStatus: true, SessionsSelf: true}
	for _, a := range AllActions {
		if Can("courier", a) != allowed[a] {
			t.Errorf("entregador: %s = %v, esperado %v", a, Can("courier", a), allowed[a])
		}
	}
}

func TestAuditorIsReadOnly(t *testing.T) {
	for _, a := range AllActions {
		s := string(a)
		readOnly := strings.HasSuffix(s, ".read") || a == Export || a == SessionsSelf
		if Can("auditor", a) && !readOnly {
			t.Errorf("auditor com ação de escrita %s", a)
		}
	}
}

func TestOnlyOwnerAdministersTenant(t *testing.T) {
	for _, r := range Roles() {
		if Can(r, TenantAdmin) != (r == "owner") {
			t.Errorf("%s: tenant.admin = %v", r, Can(r, TenantAdmin))
		}
	}
	for _, r := range []string{"dispatcher", "attendant", "courier", "auditor"} {
		if Can(r, SessionsRevokeAny) || Can(r, UsersManage) {
			t.Errorf("%s administra usuários ou sessões alheias", r)
		}
	}
	for _, r := range []string{"attendant", "courier", "auditor"} {
		if Can(r, OrdersCancel) || Can(r, DeliveriesAssign) || Can(r, DeliveriesReassign) {
			t.Errorf("%s pode cancelar ou atribuir", r)
		}
	}
}

// Mexer no dinheiro registrado (recebimento pela loja, estorno, caixa do entregador) é só de
// quem responde pelo financeiro.
func TestOnlyOwnerAndManagerManageFinance(t *testing.T) {
	for _, r := range Roles() {
		want := r == "owner" || r == "manager"
		if Can(r, FinanceManage) != want {
			t.Errorf("%s: finance.manage = %v, esperado %v", r, Can(r, FinanceManage), want)
		}
	}
}
