import { afterEach, describe, expect, it } from 'vitest'
import { setFetch } from './api'
import { record, startQueue } from './courierQueue'
import { makeCommand } from './offlineQueue'

// Arquivo próprio: a fila é um estado do módulo, e a rede presa de outro teste atrasaria este.
afterEach(() => setFetch((...a) => fetch(...a)))

describe('recebimento vai junto só com a conclusão', () => {
  it('a conclusão leva o recebimento; a coleta nunca', async () => {
    const bodies: Record<string, unknown>[] = []
    setFetch(async (_, init) => {
      bodies.push(JSON.parse(String(init?.body)))
      return new Response(JSON.stringify({ id: 'd', order_id: 'o', status: 'delivered', version: 9 }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    })
    await startQueue({ userId: 'u-pay', tenantId: 't1' })
    const pay = { method: 'cash' as const, amount_cents: 1000, tendered_cents: 2000 }
    await record('d-pay', 'pickup', 3, undefined, pay)
    await record('d-pay', 'complete', 3, undefined, pay)
    expect(bodies[0]).not.toHaveProperty('payment')
    expect(bodies[1]).toMatchObject({ expected_version: 4, payment: pay })
  })
})

describe('comando da fila', () => {
  it('só a conclusão guarda o recebimento', () => {
    const who = { userId: 'u', tenantId: 't' }
    const pay = { method: 'pix' as const, amount_cents: 500 }
    expect(makeCommand([], who, 'd', 'pickup', 1, 0, undefined, pay).payment).toBeUndefined()
    expect(makeCommand([], who, 'd', 'fail', 1, 0, 'ausente', pay).payment).toBeUndefined()
    expect(makeCommand([], who, 'd', 'complete', 1, 0, undefined, pay).payment).toEqual(pay)
  })
})
