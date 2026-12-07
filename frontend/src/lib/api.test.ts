import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, request, setFetch, setUnauthenticatedHandler } from './api'
import { keyFor, withIntent } from './intent'

type Call = { url: string; init: RequestInit }

function fake(status: number, body: unknown, headers: Record<string, string> = {}) {
  const calls: Call[] = []
  setFetch(async (url, init) => {
    calls.push({ url: String(url), init: init ?? {} })
    return new Response(body === undefined ? null : JSON.stringify(body), { status, headers })
  })
  return calls
}

afterEach(() => setUnauthenticatedHandler(() => {}))

describe('request', () => {
  it('envia CSRF e Idempotency-Key em comandos, e nada disso em leituras', async () => {
    const calls = fake(200, {})
    await api.assign('d1', 'c1', 3, 'chave-1234')
    await api.board()
    const h0 = calls[0]!.init.headers as Record<string, string>
    const h1 = calls[1]!.init.headers as Record<string, string>
    expect(h0['X-CSRF-Protection']).toBe('1')
    expect(h0['Idempotency-Key']).toBe('chave-1234')
    expect(JSON.parse(String(calls[0]!.init.body))).toEqual({ courier_id: 'c1', expected_version: 3 })
    expect(calls[0]!.init.credentials).toBe('same-origin')
    expect(h1['X-CSRF-Protection']).toBeUndefined()
  })

  it('converte problema RFC 9457 em ApiError com Retry-After', async () => {
    fake(429, { code: 'rate_limited', detail: 'muitas tentativas' }, { 'Retry-After': '120' })
    const err = await api.login('a@b.c', 'x').catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(429)
    expect(err.retryAfter).toBe(120)
  })

  it('401 fora do login avisa a aplicação; no login, não', async () => {
    const handler = vi.fn()
    setUnauthenticatedHandler(handler)
    fake(401, { code: 'unauthenticated', detail: 'sessão revogada' })
    await request('GET', '/api/v1/me').catch(() => {})
    await request('POST', '/api/v1/auth/login', {}).catch(() => {})
    expect(handler).toHaveBeenCalledTimes(1)
  })

  it('falha de rede vira ApiError status 0', async () => {
    setFetch(async () => { throw new TypeError('Failed to fetch') })
    const err = await api.board().catch((e) => e)
    expect(err.isNetwork).toBe(true)
  })
})

describe('withIntent', () => {
  it('reutiliza a chave após falha de rede e troca após sucesso', async () => {
    const seen: string[] = []
    let fail = true
    const run = async (k: string) => {
      seen.push(k)
      if (fail) throw new ApiError(0, 'network', 'sem rede')
      return 'ok'
    }
    await withIntent('assign:d1:1', run).catch(() => {})
    fail = false
    await withIntent('assign:d1:1', run)
    expect(seen[0]).toBe(seen[1])
    expect(keyFor('assign:d1:1')).not.toBe(seen[0])
  })

  it('troca a chave após erro definitivo (ex.: conflito)', async () => {
    const seen: string[] = []
    const run = async (k: string) => { seen.push(k); throw new ApiError(409, 'conflict', 'versão') }
    await withIntent('cancel:o1:2', run).catch(() => {})
    await withIntent('cancel:o1:2', run).catch(() => {})
    expect(seen[0]).not.toBe(seen[1])
  })
})
