// Cliente da API. Regras do contrato (backend/api/openapi.yaml):
// - sessão por cookie HttpOnly (o JavaScript nunca vê o token);
// - todo método que altera estado leva X-CSRF-Protection: 1;
// - comandos levam Idempotency-Key; repetir a MESMA intenção deve reutilizar a MESMA chave.

import type { Payment } from './payment'
import type { Subscription } from './subscription'
import type { LiveCourier, Trail, TrackingConfig } from './tracking'

export type Role = 'owner' | 'manager' | 'dispatcher' | 'attendant' | 'courier' | 'auditor'

export interface Me {
  user_id: string
  tenant_id: string
  session_id: string
  role: Role
  permissions: string[]
}

export interface Customer { id: string; name: string; phone: string; notes: string; version: number }

export interface AddressInput {
  label?: string
  street: string
  number?: string
  complement?: string
  district?: string
  city: string
  state: string
  postal_code?: string
  reference?: string
  lat?: number | null
  lng?: number | null
  location_confirmed?: boolean
  /** Origem: manual (padrão) ou a sugestão escolhida explicitamente. */
  source?: 'manual' | 'lai' | 'correction'
  source_ref?: string
}
export interface Address extends AddressInput {
  id: string; customer_id: string; quality: string; precision: string; location_accuracy_m: number | null; version: number
}

export interface AddressObservation {
  id: string; address_id: string; delivery_id: string
  lat: number; lng: number; accuracy_m: number; observed_at: string
  status: 'pending' | 'accepted' | 'rejected'; reviewed_at: string | null; review_note: string; version: number
}
export interface PendingObservation extends AddressObservation {
  customer_name: string; street: string; number: string; district: string; city: string; reference: string
  current_lat: number | null; current_lng: number | null; distance_m: number | null
}

export interface PrecisionCounts { point: number; street: number; locality: number; unknown: number }
export interface AddressMetrics {
  days: number; since: string
  addresses: { total: number; by_source: { manual: number; lai: number; correction: number; provider: number }; by_precision: PrecisionCounts }
  cities: { city: string; state: string; total: number; by_precision: PrecisionCounts }[]
  observations: {
    pending: number; accepted: number; rejected: number
    accepted_with_previous: number; accepted_without_previous: number
    error_median_m: number | null; error_p90_m: number | null
  }
  corrections: number
}

export interface AddressSuggestion {
  kind: 'street' | 'locality' | 'correction' | 'provider'
  ref: string
  label: string
  street: string; district: string; city: string; state: string; postal_code: string
  lat: number | null; lng: number | null
  precision: 'point' | 'street' | 'locality' | 'unknown'
  source: 'lai' | 'correction' | 'provider'
  strength: 'strong' | 'weak'
  matched_via: string
}
export interface AddressSearchResult {
  suggestions: AddressSuggestion[]
  number_hint: string
  provider: { name?: string; status: 'not_configured' | 'not_needed' | 'used' | 'unavailable' }
}

export interface AddressSnapshot {
  street: string; number: string; complement: string; district: string; city: string; state: string
  postal_code: string; reference: string; lat: number | null; lng: number | null; quality: string
}

export interface Order {
  id: string
  customer_id: string
  status: string
  subtotal_cents: number
  delivery_fee_cents: number
  total_cents: number
  payment_method: string
  payment_status: string
  address: AddressSnapshot
  version: number
  delivery_id?: string
  /** Taxa que a tabela sugeria na criação; null quando o lugar não tinha preço. */
  suggested_fee_cents: number | null
}

/** Pessoa da equipe (D-14). email e phone vazios quando ela não usa aquele jeito de entrar. */
export interface TeamMember {
  user_id: string; name: string; email: string; phone: string; role: Role
  status: 'pending' | 'active' | 'inactive'
  version: number
  can_manage: boolean
}
export interface Team {
  members: TeamMember[]
  roles: Role[]
  unlinked_couriers: { id: string; name: string; phone: string }[]
}
export interface TeamInput { name: string; role: string; email: string; phone: string; courier_id?: string }
export interface AccessLink { code: string; expires_at: string; store_name: string; name: string; phone: string }
export interface AccessLinkView { store_name: string; name: string; logins: string[] }

/** Preço da entrega num bairro ou localidade (D-13). */
export interface DeliveryFee { id: string; place: string; city: string; fee_cents: number; version: number }
export interface DeliveryFeeTable {
  fees: DeliveryFee[]
  unpriced: { place: string; city: string; addresses: number }[]
}

/** Linha do pedido. O entregador não recebe o preço de cada item. */
export interface OrderLine { description: string; quantity: number; unit_price_cents?: number }

export interface BoardItem extends Order {
  items: OrderLine[]
  notes: string
  delivery_status: string
  delivery_version: number
  courier_id?: string
  customer_name: string
}

/** Pedido no histórico: como no painel, mais quando entrou e como terminou. */
export interface HistoryItem extends BoardItem {
  created_at: string
  finished_at: string | null
  cancel_reason: string
  failure_reason: string
}
export interface HistoryPage {
  from: string; to: string; timezone: string
  total: number; page_size: number
  orders: HistoryItem[]
  /** Marca da próxima página; vazia na última. */
  next: string
}

export interface Courier { id: string; user_id?: string; name: string; phone: string; vehicle: string; status: string; version: number }
export interface Delivery { id: string; order_id: string; status: string; courier_id?: string; failure_reason?: string; version: number }

export interface CourierTask {
  delivery: Delivery
  order_status: string
  address: AddressSnapshot
  total_cents: number
  payment_method: string
  payment_status: string
  /** Já registrado como recebido (ex.: Pix confirmado pela loja). */
  received_cents?: number
  customer_name: string
  customer_phone: string
  /** Ausentes na lista guardada no aparelho por uma versão anterior. */
  items?: OrderLine[]
  notes?: string
  /** Ordem na rota vigente; null = fora de rota planejada. */
  stop_position: number | null
}

/** Caixa do entregador: dinheiro recebido (com estornos), entregue à loja e o que está com ele. */
export interface CourierCash {
  courier_id: string
  name: string
  received_cents: number
  handed_cents: number
  in_hand_cents: number
  last_handover_at: string | null
}
export interface PaymentEntry {
  id: string; order_id: string; delivery_id?: string; courier_id?: string
  kind: 'receipt' | 'reversal'; method: 'cash' | 'card' | 'pix'; amount_cents: number; tendered_cents?: number
  reverses_id?: string; reversed_by?: string; reason?: string; recorded_by: string; recorded_at: string; device_at?: string
}
export interface OrderPayments { entries: PaymentEntry[]; received_cents: number }
export interface Divergence {
  order_id: string; customer_name: string; kind: string; total_cents: number; received_cents: number; courier_name: string | null
}
export interface DailyReport {
  date: string; timezone: string; by_method: { cash: number; card: number; pix: number }
  receipts_cents: number; reversals_cents: number; net_cents: number; handed_cents: number; divergences: Divergence[]
}
export type PayKind = 'none' | 'per_delivery' | 'daily_plus_per_delivery'
export interface PayRule { id: string; kind: PayKind; per_delivery_cents: number; daily_cents: number; effective_from: string; created_by: string }
export interface CourierPay {
  courier_id: string; name: string; deliveries: number; per_delivery_cents: number; days: number
  daily_cents: number; adjustments_cents: number; total_cents: number
}
export interface FailedTrip {
  delivery_id: string; order_id: string; courier_id: string; courier_name: string; finished_at: string
  failure_reason: string; paid_cents: number; adjustment_id: string | null; reversed: boolean
}
export interface PayReport { from: string; to: string; timezone: string; couriers: CourierPay[]; failed_trips: FailedTrip[] }
export interface CashHandover {
  id: string; courier_id: string; amount_cents: number; expected_cents: number; note?: string; received_by: string; received_at: string
}

export interface EstablishmentLocation { lat: number; lng: number; return_to_origin: boolean; version: number }
export interface RoutePlan {
  id: string
  status: 'proposed' | 'failed' | 'applied'
  solver_status: string
  estimate_method: string
  origin: { lat: number; lng: number }
  routes: {
    courier_id: string
    distance_m: number
    duration_s: number
    /** Só para quem já está na rua: de onde a rota parte (estimado). */
    start?: 'origin' | 'in_execution' | 'last_delivered' | 'live'
    /** Entregas a caminho, mantidas à frente e fora do cálculo. */
    frozen?: string[]
    stops: { delivery_id: string; leg_m: number; arrival_s: number }[]
  }[]
  unallocated: { delivery_id: string; reason: string }[]
  reason: string
  changes: RouteChange[]
}

/** O que a proposta muda na rota vigente de um entregador. Custos na mesma conta do cálculo. */
export interface RouteChange {
  courier_id: string
  had_route: boolean
  added: string[]
  removed: string[]
  reordered: boolean
  current_cost: number | null
  proposed_cost: number
}

/** Rota vigente ainda não confirmada pelo entregador. */
export interface RouteNotice { route_id: string; revision: number; created_at: string }
export interface ActiveRoute { courier_id: string; route_id: string; revision: number; created_at: string; acknowledged_at: string | null }

/** Link do cliente: o código só vem nesta resposta. */
export interface OrderLink { code: string; expires_at: string; store_name: string; customer_phone: string }

export interface OrderItemInput { description: string; quantity: number; unit_price_cents: number }

// Servidor reiniciando ou fora: quem responde é o proxy (502/504) ou a API sem banco (503).
const DOWN = [502, 503, 504]

/** Erro da API no formato RFC 9457. status 0 = falha de rede. */
export class ApiError extends Error {
  constructor(
    public readonly status: number,
    public readonly code: string,
    detail: string,
    public readonly retryAfter?: number,
  ) {
    super(detail)
    this.name = 'ApiError'
  }
  /** Não deu para falar com o servidor: sem rede ou servidor fora. O comando pode ou não ter sido feito. */
  get isNetwork() { return this.status === 0 || DOWN.includes(this.status) }
  get isConflict() { return this.status === 409 }
  get isUnauthenticated() { return this.status === 401 }
}

export function newKey(): string {
  return crypto.randomUUID()
}

type Fetch = typeof fetch
let fetchImpl: Fetch = (...args) => fetch(...args)
/** Só para testes. */
export function setFetch(f: Fetch) { fetchImpl = f }

let onUnauthenticated: (() => void) | undefined
export function setUnauthenticatedHandler(fn: () => void) { onUnauthenticated = fn }

/** timeoutMs: desiste da chamada depois desse tempo e trata como falta de conexão (status 0). */
export async function request<T>(method: string, path: string, body?: unknown, idempotencyKey?: string, timeoutMs?: number): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  if (method !== 'GET' && method !== 'HEAD') headers['X-CSRF-Protection'] = '1'
  if (idempotencyKey) headers['Idempotency-Key'] = idempotencyKey

  const offline = () => new ApiError(0, 'network', 'Sem conexão com o servidor. Confira a internet e tente de novo.')
  let res: Response
  let text: string
  try {
    res = await fetchImpl(path, {
      method,
      headers,
      credentials: 'same-origin',
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: timeoutMs ? AbortSignal.timeout(timeoutMs) : undefined,
    })
    if (res.status === 204) return undefined as T
    text = await res.text()
  } catch {
    throw offline()
  }
  let data: unknown = undefined
  if (text) {
    try { data = JSON.parse(text) } catch { data = undefined }
  }
  if (!res.ok) {
    const p = (data ?? {}) as { code?: string; detail?: string }
    const retry = Number(res.headers.get('Retry-After') ?? '') || undefined
    const err = new ApiError(res.status, p.code ?? 'http_' + res.status, p.detail ?? (DOWN.includes(res.status) ? 'O servidor está fora do ar por um momento. Tente de novo em instantes.' : `Erro ${res.status}`), retry)
    if (err.isUnauthenticated && path !== '/api/v1/auth/login') onUnauthenticated?.()
    throw err
  }
  return data as T
}

const enc = encodeURIComponent

export const api = {
  login: (email: string, password: string) =>
    request<{ role: Role; tenant_id: string; user_id: string }>('POST', '/api/v1/auth/login', { email, password }),
  logout: () => request<void>('POST', '/api/v1/auth/logout'),
  changePassword: (current_password: string, new_password: string) =>
    request<void>('POST', '/api/v1/auth/password', { current_password, new_password }),
  me: () => request<Me>('GET', '/api/v1/me'),

  team: () => request<Team>('GET', '/api/v1/team'),
  createMember: (m: TeamInput, key: string) => request<TeamMember>('POST', '/api/v1/team', m, key),
  updateMember: (m: TeamMember, next: TeamInput, key: string) =>
    request<TeamMember>('PUT', `/api/v1/team/${enc(m.user_id)}`, { ...next, expected_version: m.version }, key),
  setMemberAccess: (m: TeamMember, action: 'deactivate' | 'reactivate', key: string) =>
    request<TeamMember>('POST', `/api/v1/team/${enc(m.user_id)}/${action}`, { expected_version: m.version }, key),
  /** Sem chave de reenvio: o código só existe nesta resposta. Repetir cancela o link anterior. */
  createAccessLink: (id: string) => request<AccessLink>('POST', `/api/v1/team/${enc(id)}/access-link`),
  disconnectMember: (id: string) =>
    request<{ revoked: number }>('POST', `/api/v1/users/${enc(id)}/sessions/revoke`, { reason: 'desconectado pela tela Equipe' }),
  openAccessLink: (code: string) => request<AccessLinkView>('POST', '/api/v1/public/access-link', { code }),
  useAccessLink: (code: string, password: string) =>
    request<void>('POST', '/api/v1/public/access-link/password', { code, password }),

  searchCustomers: (q: string) => request<Customer[]>('GET', '/api/v1/customers?q=' + enc(q)),
  createCustomer: (c: { name: string; phone: string }, key: string) =>
    request<Customer>('POST', '/api/v1/customers', c, key),
  recordLocation: (deliveryId: string, p: { lat: number; lng: number; accuracy_m: number }, key: string) =>
    request<AddressObservation>('POST', `/api/v1/deliveries/${enc(deliveryId)}/location`, p, key),
  addressMetrics: (days: number) => request<AddressMetrics>('GET', '/api/v1/address-metrics?days=' + days),
  pendingObservations: () => request<PendingObservation[]>('GET', '/api/v1/address-observations'),
  reviewObservation: (id: string, decision: 'accept' | 'reject', note: string, expected_version: number, key: string) =>
    request<{ observation: AddressObservation; address: Address | null }>('POST',
      `/api/v1/address-observations/${enc(id)}/review`, { decision, note, expected_version }, key),
  searchAddress: (q: string) => request<AddressSearchResult>('GET', '/api/v1/lai/search?q=' + enc(q)),
  listAddresses: (customerId: string) => request<Address[]>('GET', `/api/v1/customers/${enc(customerId)}/addresses`),
  addAddress: (customerId: string, a: AddressInput, key: string) =>
    request<Address>('POST', `/api/v1/customers/${enc(customerId)}/addresses`, a, key),

  deliveryFees: () => request<DeliveryFeeTable>('GET', '/api/v1/delivery-fees'),
  suggestedFee: (addressId: string) =>
    request<{ suggestion: DeliveryFee | null }>('GET', `/api/v1/addresses/${enc(addressId)}/delivery-fee`),
  createDeliveryFee: (place: string, city: string, fee_cents: number, key: string) =>
    request<DeliveryFee>('POST', '/api/v1/delivery-fees', { place, city, fee_cents }, key),
  setDeliveryFee: (f: DeliveryFee, fee_cents: number, key: string) =>
    request<DeliveryFee>('PUT', `/api/v1/delivery-fees/${enc(f.id)}`, { fee_cents, expected_version: f.version }, key),
  removeDeliveryFee: (f: DeliveryFee, key: string) =>
    request<DeliveryFee>('POST', `/api/v1/delivery-fees/${enc(f.id)}/remove`, { expected_version: f.version }, key),

  board: () => request<BoardItem[]>('GET', '/api/v1/orders'),
  orderHistory: (p: { from: string; to: string; q: string; page: string }) =>
    request<HistoryPage>('GET', '/api/v1/order-history?' + new URLSearchParams(p).toString()),
  createOrder: (o: {
    customer_id: string; address_id: string; items: OrderItemInput[]
    delivery_fee_cents: number; payment_method: string; notes?: string
  }, key: string) => request<Order>('POST', '/api/v1/orders', o, key),
  advanceOrder: (id: string, to: string, expected_version: number, key: string) =>
    request<Order>('POST', `/api/v1/orders/${enc(id)}/advance`, { to, expected_version }, key),
  cancelOrder: (id: string, reason: string, expected_version: number, key: string) =>
    request<Order>('POST', `/api/v1/orders/${enc(id)}/cancel`, { reason, expected_version }, key),
  createOrderLink: (id: string) => request<OrderLink>('POST', `/api/v1/orders/${enc(id)}/links`),
  revokeOrderLinks: (id: string) => request<{ revoked: number }>('POST', `/api/v1/orders/${enc(id)}/links/revoke`),

  couriers: () => request<Courier[]>('GET', '/api/v1/couriers'),
  assign: (deliveryId: string, courier_id: string, expected_version: number, key: string) =>
    request<Delivery>('POST', `/api/v1/deliveries/${enc(deliveryId)}/assign`, { courier_id, expected_version }, key),

  establishmentLocation: () => request<{ location: EstablishmentLocation | null }>('GET', '/api/v1/establishment/location'),
  setEstablishmentLocation: (l: { lat: number; lng: number; return_to_origin: boolean; expected_version: number }) =>
    request<{ location: EstablishmentLocation }>('PUT', '/api/v1/establishment/location', l),
  createRoutePlan: (max_stops_per_courier: number, reason: string, key: string) =>
    request<RoutePlan>('POST', '/api/v1/route-plans', { max_stops_per_courier, reason }, key),
  applyRoutePlan: (id: string, key: string) => request<RoutePlan>('POST', `/api/v1/route-plans/${enc(id)}/apply`, undefined, key),

  myCourier: () => request<Courier>('GET', '/api/v1/courier/me'),
  setCourierStatus: (id: string, status: string, key: string) =>
    request<Courier>('POST', `/api/v1/couriers/${enc(id)}/status`, { status }, key),
  tasks: () => request<CourierTask[]>('GET', '/api/v1/courier/tasks'),
  myCash: () => request<CourierCash>('GET', '/api/v1/courier/cash'),
  orderPayments: (orderId: string) => request<OrderPayments>('GET', `/api/v1/orders/${enc(orderId)}/payments`),
  recordPayment: (orderId: string, p: Payment, key: string) =>
    request<PaymentEntry>('POST', `/api/v1/orders/${enc(orderId)}/payments`, p, key),
  reversePayment: (entryId: string, reason: string, key: string) =>
    request<PaymentEntry>('POST', `/api/v1/payments/${enc(entryId)}/reverse`, { reason }, key),
  daily: (date?: string) => request<DailyReport>('GET', '/api/v1/finance/daily' + (date ? `?date=${enc(date)}` : '')),
  courierPay: (from?: string, to?: string) =>
    request<PayReport>('GET', '/api/v1/finance/courier-pay' + (from && to ? `?from=${enc(from)}&to=${enc(to)}` : '')),
  myPay: () => request<PayReport>('GET', '/api/v1/courier/pay'),
  payRules: () => request<PayRule[]>('GET', '/api/v1/finance/courier-pay/rules'),
  setPayRule: (kind: PayKind, perDeliveryCents: number, dailyCents: number, key: string) =>
    request<PayRule>('POST', '/api/v1/finance/courier-pay/rules', { kind, per_delivery_cents: perDeliveryCents, daily_cents: dailyCents }, key),
  payTrip: (deliveryId: string, amountCents: number, reason: string, key: string) =>
    request<unknown>('POST', `/api/v1/deliveries/${enc(deliveryId)}/trip-pay`, { amount_cents: amountCents, reason }, key),
  reverseTripPay: (adjustmentId: string, reason: string, key: string) =>
    request<unknown>('POST', `/api/v1/courier-pay-adjustments/${enc(adjustmentId)}/reverse`, { reason }, key),
  subscription: () => request<Subscription>('GET', '/api/v1/subscription'),
  // Posição do entregador (D-09). Sem chave de idempotência: repetir só acrescenta um ponto.
  trackingConfig: () => request<TrackingConfig>('GET', '/api/v1/courier/tracking'),
  sendPosition: (f: { lat: number; lng: number; accuracy_m: number; device_at?: string }) =>
    request<{ stored: boolean }>('POST', '/api/v1/courier/positions', f, undefined, 10_000),
  myTrail: (date?: string) => request<Trail>('GET', '/api/v1/courier/positions' + (date ? `?date=${enc(date)}` : '')),
  liveCouriers: () => request<LiveCourier[]>('GET', '/api/v1/couriers/live'),
  cashAll: () => request<CourierCash[]>('GET', '/api/v1/finance/cash'),
  recordHandover: (courierId: string, amountCents: number, note: string, key: string) =>
    request<CashHandover>('POST', `/api/v1/couriers/${enc(courierId)}/cash-handovers`, { amount_cents: amountCents, note }, key),
  routeNotice: () => request<{ pending: RouteNotice | null }>('GET', '/api/v1/courier/route-notice'),
  acknowledgeRoute: (id: string, key: string) =>
    request<{ route_id: string; revision: number; acknowledged_at: string }>('POST', `/api/v1/courier/routes/${enc(id)}/acknowledge`, undefined, key),
  activeRoutes: () => request<ActiveRoute[]>('GET', '/api/v1/routes/active'),
  step: (deliveryId: string, step: 'pickup' | 'depart' | 'complete', expected_version: number, key: string) =>
    request<Delivery>('POST', `/api/v1/deliveries/${enc(deliveryId)}/${step}`, { expected_version }, key),
  fail: (deliveryId: string, reason: string, expected_version: number, key: string) =>
    request<Delivery>('POST', `/api/v1/deliveries/${enc(deliveryId)}/fail`, { reason, expected_version }, key),
  /** Passo vindo da fila offline: inclui a hora registrada no aparelho (device_at). */
  // Rede que "conecta" mas não responde não pode prender a fila: desiste em 15 s e tenta depois.
  courierStep: (deliveryId: string, step: 'pickup' | 'depart' | 'complete' | 'fail', body: Record<string, unknown>, key: string) =>
    request<Delivery>('POST', `/api/v1/deliveries/${enc(deliveryId)}/${step}`, body, key, 15_000),
}
