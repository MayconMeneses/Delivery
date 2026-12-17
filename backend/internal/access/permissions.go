package access

import "sort"

// Action é uma ação sobre um recurso (seção 9 da diretriz: matriz por ação e recurso).
type Action string

const (
	CustomersRead        Action = "customers.read"
	CustomersWrite       Action = "customers.write"
	OrdersRead           Action = "orders.read"
	OrdersCreate         Action = "orders.create"
	OrdersAdvance        Action = "orders.advance"
	OrdersCancel         Action = "orders.cancel"
	DeliveriesRead       Action = "deliveries.read"
	DeliveriesAssign     Action = "deliveries.assign"
	DeliveriesReassign   Action = "deliveries.reassign"
	DeliveriesCourierOps Action = "deliveries.courier_step" // coletar, sair, concluir, insucesso (só a própria entrega)
	CouriersRead         Action = "couriers.read"
	CouriersManage       Action = "couriers.manage"
	CouriersOwnStatus    Action = "couriers.own_status" // entregador fica disponível/offline
	LocationRead         Action = "location.read"
	FinanceRead          Action = "finance.read"
	// FinanceManage: registrar recebimento pela loja, estornar e receber o dinheiro do entregador.
	FinanceManage     Action = "finance.manage"
	AuditRead         Action = "audit.read"
	Export            Action = "export"
	UsersManage       Action = "users.manage"
	SessionsRevokeAny Action = "sessions.revoke_any"
	SessionsSelf      Action = "sessions.self" // ver e encerrar as próprias sessões
	TenantAdmin       Action = "tenant.admin"  // plano, assinatura, configurações do estabelecimento
	// AddressesReviewLocation: aceitar ou recusar o ponto que o entregador registrou na porta.
	AddressesReviewLocation Action = "addresses.review_location"
	RoutesPlan              Action = "routes.plan"  // calcular e ver propostas de rota
	RoutesApply             Action = "routes.apply" // tornar a proposta vigente
)

// AllActions lista todas as ações conhecidas (usada em testes e documentação).
var AllActions = []Action{
	CustomersRead, CustomersWrite, OrdersRead, OrdersCreate, OrdersAdvance, OrdersCancel,
	DeliveriesRead, DeliveriesAssign, DeliveriesReassign, DeliveriesCourierOps,
	CouriersRead, CouriersManage, CouriersOwnStatus, LocationRead, FinanceRead, AuditRead,
	Export, UsersManage, SessionsRevokeAny, SessionsSelf, TenantAdmin, AddressesReviewLocation,
	RoutesPlan, RoutesApply, FinanceManage,
}

func set(a ...Action) map[Action]bool {
	m := make(map[Action]bool, len(a))
	for _, x := range a {
		m[x] = true
	}
	return m
}

// matrix: negação por padrão; só o que está listado é permitido.
// O superadministrador global não é um perfil de tenant e fica fora desta matriz.
var matrix = map[string]map[Action]bool{
	"owner": set(AllActions...),
	"manager": set(
		CustomersRead, CustomersWrite, OrdersRead, OrdersCreate, OrdersAdvance, OrdersCancel,
		DeliveriesRead, DeliveriesAssign, DeliveriesReassign, CouriersRead, CouriersManage,
		LocationRead, FinanceRead, AuditRead, Export, UsersManage, SessionsRevokeAny, SessionsSelf,
		AddressesReviewLocation, RoutesPlan, RoutesApply, FinanceManage,
	),
	"dispatcher": set(
		CustomersRead, CustomersWrite, OrdersRead, OrdersCreate, OrdersAdvance, OrdersCancel,
		DeliveriesRead, DeliveriesAssign, DeliveriesReassign, CouriersRead, LocationRead, SessionsSelf,
		AddressesReviewLocation, RoutesPlan, RoutesApply,
	),
	"attendant": set(
		CustomersRead, CustomersWrite, OrdersRead, OrdersCreate, DeliveriesRead, SessionsSelf,
	),
	"courier": set(DeliveriesCourierOps, CouriersOwnStatus, SessionsSelf),
	"auditor": set(
		CustomersRead, OrdersRead, DeliveriesRead, CouriersRead, FinanceRead, AuditRead, Export, SessionsSelf,
	),
}

// Can informa se o perfil pode executar a ação. Perfil desconhecido não pode nada.
func Can(role string, a Action) bool { return matrix[role][a] }

// Roles devolve os perfis da matriz em ordem estável.
func Roles() []string {
	out := make([]string, 0, len(matrix))
	for r := range matrix {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}
