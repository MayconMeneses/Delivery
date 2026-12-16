// Integração da fila offline com a API de verdade (M4, parte 1). Só roda com
// DELIVERY_E2E_URL (ex.: http://127.0.0.1:8090) e DELIVERY_SEED_PASSWORD (seed local, fictícia).
// Cria pedidos "Teste fila offline" no estabelecimento de demonstração.
import { afterAll, describe, expect, it } from 'vitest'
import { api, ApiError, newKey, setFetch } from './api'
import { type Command, effective, flush, makeCommand, MemoryStore, type Who } from './offlineQueue'

declare const process: { env: Record<string, string | undefined> }
const base = process.env.DELIVERY_E2E_URL
const password = process.env.DELIVERY_SEED_PASSWORD ?? ''

// Um "aparelho" por pessoa: cookie próprio e uma chave para simular a falta de rede.
function device() {
  let cookie = ''
  let online = true
  const f: typeof fetch = async (input, init) => {
    if (!online) throw new TypeError('Failed to fetch')
    const headers = new Headers(init?.headers)
    if (cookie) headers.set('cookie', cookie)
    const res = await fetch(base + String(input), { ...init, headers })
    const set = res.headers.getSetCookie().map((c) => c.split(';')[0] ?? '').filter(Boolean)
    if (set.length) cookie = set.join('; ')
    return res
  }
  return { use: () => setFetch(f), offline: (v: boolean) => { online = !v } }
}

const owner = device()
const courier = device()
const created: string[] = []
const as = async <T>(d: ReturnType<typeof device>, fn: () => Promise<T>) => { d.use(); return fn() }

async function readyDeliveryForCourier(courierId: string) {
  let c: { id: string } | undefined
  let addresses: { id: string }[] = []
  for (const cu of await as(owner, () => api.searchCustomers(''))) {
    addresses = await as(owner, () => api.listAddresses(cu.id))
    if (addresses.length) { c = cu; break }
  }
  if (!c) throw new Error('nenhum cliente com endereço no estabelecimento de demonstração')
  const customerId = c.id
  let o = await as(owner, () => api.createOrder({
    customer_id: customerId, address_id: addresses[0]!.id, delivery_fee_cents: 0, payment_method: 'pix',
    items: [{ description: 'Teste fila offline', quantity: 1, unit_price_cents: 100 }],
  }, newKey()))
  created.push(o.id)
  const deliveryId = o.delivery_id!
  for (const to of ['preparing', 'ready']) o = await as(owner, () => api.advanceOrder(o.id, to, o.version, newKey()))
  const d = await as(owner, () => api.assign(deliveryId, courierId, 1, newKey()))
  return { order: o, delivery: d }
}

// 30 s por teste: o login calcula o hash da senha, que demora sob carga (o padrão de 5 s estourou
// quando rodou logo depois da suíte do backend e os testes seguintes ficaram sem sessão).
describe.skipIf(!base || !password)('fila offline contra a API real', { timeout: 30_000 }, () => {
  let who: Who
  let courierId = ''
  // Não deixa pedidos de teste abertos no painel: cancela o que ainda não terminou.
  afterAll(async () => {
    const board = await as(owner, () => api.board()).catch(() => [])
    for (const o of board) {
      if (!created.includes(o.id)) continue
      await as(owner, () => api.cancelOrder(o.id, 'fim do teste da fila offline', o.version, newKey())).catch(() => {})
    }
    setFetch((...a) => fetch(...a))
  })

  it('prepara: login do dono e do entregador', async () => {
    await as(owner, () => api.login('dono@demo.invalid', password))
    const me = await as(courier, () => api.login('entregador@demo.invalid', password))
    who = { userId: me.user_id, tenantId: me.tenant_id }
    const all = await as(owner, () => api.couriers())
    courierId = all.find((c) => c.user_id === me.user_id)!.id
    expect(courierId).toBeTruthy()
  })

  it('passos registrados sem rede chegam em ordem quando a rede volta; reenvio não repete', async () => {
    const { delivery } = await readyDeliveryForCourier(courierId)
    const store = new MemoryStore()
    const send = (c: Command) => api.courierStep(c.deliveryId, c.step,
      { expected_version: c.expectedVersion, device_at: c.deviceAt }, c.id)
    courier.use()
    courier.offline(true)
    for (const s of ['pickup', 'depart', 'complete'] as const) {
      await store.put(makeCommand(await store.all(), who, delivery.id, s, delivery.version, Date.now()))
      const r = await flush(store, who, send, () => Date.now())
      expect(r.offline).toBe(true)
    }
    expect(effective(delivery.id, delivery.status, delivery.version, await store.all()).status).toBe('delivered')
    courier.offline(false)
    const r = await flush(store, who, send, () => Date.now())
    expect(r).toMatchObject({ sent: 3, rejected: 0, offline: false })
    const done = (await store.all()).sort((a, b) => a.seq - b.seq)
    // Resposta perdida: o aparelho reenvia a coleta com a mesma chave, depois da entrega concluída.
    const again = await send(done[0]!) as { status: string; version: number }
    expect(again).toMatchObject({ status: 'picked_up', version: delivery.version + 1 })
    const tasks = await api.tasks()
    expect(tasks.find((t) => t.delivery.id === delivery.id)).toBeUndefined() // concluída sai da lista
  })

  it('pedido cancelado enquanto o entregador estava sem rede: coleta e saída recusadas', async () => {
    const { order, delivery } = await readyDeliveryForCourier(courierId)
    const store = new MemoryStore()
    const send = (c: Command) => api.courierStep(c.deliveryId, c.step,
      { expected_version: c.expectedVersion, device_at: c.deviceAt }, c.id)
    courier.use()
    courier.offline(true)
    for (const s of ['pickup', 'depart'] as const) {
      await store.put(makeCommand(await store.all(), who, delivery.id, s, delivery.version, Date.now()))
    }
    await flush(store, who, send, () => Date.now())
    await as(owner, () => api.cancelOrder(order.id, 'cliente desistiu', order.version, newKey()))
    courier.use()
    courier.offline(false)
    const r = await flush(store, who, send, () => Date.now())
    expect(r).toMatchObject({ sent: 0, rejected: 2 })
    const cmds = await store.all()
    expect(cmds.every((c) => c.state === 'rejected')).toBe(true)
    expect(cmds.some((c) => /anterior/.test(c.error ?? ''))).toBe(true)
  })

  it('sessão encerrada: a fila fica guardada e pede login', async () => {
    const { delivery } = await readyDeliveryForCourier(courierId)
    const store = new MemoryStore()
    await store.put(makeCommand([], who, delivery.id, 'pickup', delivery.version, Date.now()))
    await as(courier, () => api.logout())
    const r = await flush(store, who, (c) => api.courierStep(c.deliveryId, c.step,
      { expected_version: c.expectedVersion, device_at: c.deviceAt }, c.id), () => Date.now())
    expect(r.needsLogin).toBe(true)
    expect((await store.all())[0]!.state).toBe('pending')
    expect(new ApiError(401, 'x', 'y').isUnauthenticated).toBe(true)
  })
})
