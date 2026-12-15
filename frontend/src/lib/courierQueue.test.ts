import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, request, setFetch } from './api'
import { commands, record, RECORD_WAIT_MS, startQueue } from './courierQueue'

// Rede que aceita a conexão e nunca responde (o caso comum na rua); só para quando a chamada desiste.
function hang() {
  setFetch((_, init) => new Promise((_, reject) => {
    init?.signal?.addEventListener('abort', () => reject(new DOMException('tempo esgotado', 'TimeoutError')))
  }))
}

afterEach(() => {
  vi.useRealTimers()
  setFetch((...a) => fetch(...a))
})

describe('rede que não responde', () => {
  it('a chamada com prazo desiste e vira falta de conexão', async () => {
    hang()
    const e = await request('POST', '/api/v1/x', {}, 'chave-1234', 30).catch((x: unknown) => x)
    expect(e).toBeInstanceOf(ApiError)
    expect((e as ApiError).isNetwork).toBe(true)
  })

  it('registrar não prende a tela: o passo fica guardado e aguardando envio', async () => {
    hang()
    vi.useFakeTimers({ toFake: ['setTimeout'] })
    await startQueue({ userId: 'u-hang', tenantId: 't1' })
    const done = record('d-hang', 'pickup', 3)
    await vi.advanceTimersByTimeAsync(RECORD_WAIT_MS)
    await done
    const mine = commands.value.filter((c) => c.deliveryId === 'd-hang')
    expect(mine).toHaveLength(1)
    expect(mine[0]!.state).toBe('pending')
  })
})
