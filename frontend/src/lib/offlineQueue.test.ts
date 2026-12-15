import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { type Command, effective, flush, makeCommand, MemoryStore, TTL_MS } from './offlineQueue'

const ana = { userId: 'u-ana', tenantId: 't1' }
const bia = { userId: 'u-bia', tenantId: 't1' }
const net = () => new ApiError(0, 'network', 'sem conexão')

async function queue(store: MemoryStore, who = ana, steps: [string, Command['step']][] = [], version = 3, t = 1000) {
  for (const [delivery, step] of steps) {
    const c = makeCommand(await store.all(), who, delivery, step, version, t++)
    await store.put(c)
  }
}

describe('fila offline do entregador', () => {
  it('prevê a versão de cada passo e guarda a hora do aparelho', async () => {
    const store = new MemoryStore()
    await queue(store, ana, [['d1', 'pickup'], ['d1', 'depart'], ['d1', 'complete'], ['d2', 'pickup']])
    const all = (await store.all()).sort((a, b) => a.seq - b.seq)
    expect(all.map((c) => c.expectedVersion)).toEqual([3, 4, 5, 3])
    expect(all.every((c) => c.state === 'pending' && c.deviceAt && c.expiresMs - c.createdMs === TTL_MS)).toBe(true)
    expect(new Set(all.map((c) => c.id)).size).toBe(4)
  })

  it('envia em ordem e confirma; a chave de cada comando é estável', async () => {
    const store = new MemoryStore()
    await queue(store, ana, [['d1', 'pickup'], ['d1', 'depart']])
    const keys = (await store.all()).sort((a, b) => a.seq - b.seq).map((c) => c.id)
    const sent: string[] = []
    const r = await flush(store, ana, async (c) => { sent.push(c.id) }, () => 2000)
    expect(sent).toEqual(keys)
    expect(r.sent).toBe(2)
    expect((await store.all()).every((c) => c.state === 'confirmed')).toBe(true)
  })

  it('sem rede: nada se perde e o reenvio usa a mesma chave', async () => {
    const store = new MemoryStore()
    await queue(store, ana, [['d1', 'pickup'], ['d2', 'pickup']])
    const tried: string[] = []
    let r = await flush(store, ana, async (c) => { tried.push(c.id); throw net() }, () => 2000)
    expect(r.offline).toBe(true)
    expect(tried).toHaveLength(1) // sem rede, para na primeira tentativa
    expect((await store.all()).every((c) => c.state === 'pending')).toBe(true)
    const again: string[] = []
    r = await flush(store, ana, async (c) => { again.push(c.id) }, () => 3000)
    expect(again[0]).toBe(tried[0])
    expect(r.sent).toBe(2)
  })

  it('passo recusado recusa os seguintes da mesma entrega, não os de outra', async () => {
    const store = new MemoryStore()
    await queue(store, ana, [['d1', 'pickup'], ['d1', 'depart'], ['d1', 'complete'], ['d2', 'pickup']])
    const sent: string[] = []
    const r = await flush(store, ana, async (c) => {
      sent.push(`${c.deliveryId}:${c.step}`)
      if (c.deliveryId === 'd1') throw new ApiError(409, 'conflict', 'entrega mudou')
    }, () => 2000)
    expect(sent).toEqual(['d1:pickup', 'd2:pickup'])
    const byStep = Object.fromEntries((await store.all()).map((c) => [`${c.deliveryId}:${c.step}`, c]))
    expect(byStep['d1:pickup']!.state).toBe('rejected')
    expect(byStep['d1:pickup']!.error).toBe('entrega mudou')
    expect(byStep['d1:depart']!.state).toBe('rejected')
    expect(byStep['d1:complete']!.state).toBe('rejected')
    expect(byStep['d2:pickup']!.state).toBe('confirmed')
    expect(r.rejected).toBe(3)
  })

  it('passo registrado depois da recusa não fica preso nela', async () => {
    const store = new MemoryStore()
    await queue(store, ana, [['d1', 'pickup']], 3, 1000)
    await flush(store, ana, async () => { throw new ApiError(409, 'conflict', 'mudou') }, () => 2000)
    await queue(store, ana, [['d1', 'pickup']], 5, 3000)
    const sent: Command[] = []
    await flush(store, ana, async (c) => { sent.push(c) }, () => 4000)
    expect(sent.map((c) => c.expectedVersion)).toEqual([5])
  })

  it('erro do servidor espera e segura só aquela entrega', async () => {
    const store = new MemoryStore()
    await queue(store, ana, [['d1', 'pickup'], ['d1', 'depart'], ['d2', 'pickup']])
    const sent: string[] = []
    await flush(store, ana, async (c) => {
      sent.push(`${c.deliveryId}:${c.step}`)
      if (c.deliveryId === 'd1') throw new ApiError(503, 'unavailable', 'fora do ar')
    }, () => 2000)
    expect(sent).toEqual(['d1:pickup', 'd2:pickup'])
    const d1 = (await store.all()).filter((c) => c.deliveryId === 'd1')
    expect(d1.every((c) => c.state === 'pending')).toBe(true)
    const early: string[] = []
    await flush(store, ana, async (c) => { early.push(c.step) }, () => 2500)
    expect(early).toEqual([]) // ainda dentro da espera
  })

  it('sessão expirada guarda tudo e pede login', async () => {
    const store = new MemoryStore()
    await queue(store, ana, [['d1', 'pickup'], ['d2', 'pickup']])
    const r = await flush(store, ana, async () => { throw new ApiError(401, 'unauthenticated', 'sessão expirada') }, () => 2000)
    expect(r.needsLogin).toBe(true)
    expect((await store.all()).every((c) => c.state === 'pending')).toBe(true)
  })

  it('nunca envia a fila de outra pessoa', async () => {
    const store = new MemoryStore()
    await queue(store, ana, [['d1', 'pickup']])
    await queue(store, bia, [['d9', 'pickup']])
    const sent: string[] = []
    await flush(store, bia, async (c) => { sent.push(c.userId) }, () => 2000)
    expect(sent).toEqual(['u-bia'])
    expect((await store.all()).find((c) => c.userId === 'u-ana')!.state).toBe('pending')
  })

  it('comando velho expira sem ser enviado', async () => {
    const store = new MemoryStore()
    await queue(store, ana, [['d1', 'pickup']])
    const sent: string[] = []
    const r = await flush(store, ana, async (c) => { sent.push(c.id) }, () => 1000 + TTL_MS + 1)
    expect(sent).toEqual([])
    expect(r.rejected).toBe(1)
    expect((await store.all())[0]!.error).toMatch(/12 horas/)
  })

  it('o que o entregador vê: pendente nunca parece confirmado', async () => {
    const store = new MemoryStore()
    await queue(store, ana, [['d1', 'pickup'], ['d1', 'depart']])
    let e = effective('d1', 'assigned', 3, await store.all())
    expect(e).toMatchObject({ status: 'in_transit', version: 5 })
    expect(e.waiting).toHaveLength(2)
    await flush(store, ana, async (c) => { if (c.step === 'depart') throw net() }, () => 2000)
    e = effective('d1', 'assigned', 3, await store.all())
    expect(e.waiting.map((c) => c.step)).toEqual(['depart'])
    // Servidor já refletiu a coleta e a saída: nada mais aguardando.
    await flush(store, ana, async () => {}, () => 3000)
    e = effective('d1', 'in_transit', 5, await store.all())
    expect(e).toMatchObject({ status: 'in_transit', version: 5, waiting: [] })
  })
})
