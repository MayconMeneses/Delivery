import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, request, setFetch } from './api'
import { withIntent } from './intent'
import { classify } from './offlineQueue'
import { forgetSession, loadMe, me, sessionOffline } from './session'

const saved = { user_id: 'u1', tenant_id: 't1', role: 'courier', permissions: [] }
const answer = (status: number, body: string) => setFetch(async () => new Response(body, { status }))

beforeEach(() => {
  const data = new Map<string, string>()
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => data.get(k) ?? null,
    setItem: (k: string, v: string) => void data.set(k, v),
    removeItem: (k: string) => void data.delete(k),
  })
  forgetSession()
})
afterEach(() => {
  setFetch((...a) => fetch(...a))
  vi.unstubAllGlobals()
})

async function openOnceThenReopen(status: number, body = '') {
  answer(200, JSON.stringify(saved))
  await loadMe()
  me.value = null // app fechado e aberto de novo
  answer(status, body)
  return loadMe()
}

describe('reabrir o app com o servidor fora', () => {
  it.each([[502, ''], [503, '{"code":"unavailable","detail":"banco indisponível"}'], [504, '<html></html>']])(
    '%i usa a última sessão do aparelho', async (status, body) => {
      expect((await openOnceThenReopen(status, body))?.user_id).toBe('u1')
      expect(sessionOffline.value).toBe(true)
    })

  it('401 esquece a sessão: a cópia não segura quem perdeu o acesso', async () => {
    expect(await openOnceThenReopen(401, '{"code":"unauthenticated"}')).toBeNull()
    answer(502, '')
    await expect(loadMe()).rejects.toBeInstanceOf(ApiError)
  })

  it('500 é defeito, não queda: não usa a cópia', async () => {
    await expect(openOnceThenReopen(500)).rejects.toMatchObject({ status: 500 })
  })

  it('sem sessão guardada, continua pedindo login', async () => {
    answer(502, '')
    await expect(loadMe()).rejects.toMatchObject({ isNetwork: true })
  })
})

describe('comando com o servidor fora', () => {
  it('502 mantém a chave, para a repetição não duplicar', async () => {
    const seen: string[] = []
    const run = (k: string) => { seen.push(k); return request('POST', '/api/v1/orders', {}, k) }
    answer(502, '')
    await withIntent('queda', run).catch(() => {})
    answer(200, '{}')
    await withIntent('queda', run)
    expect(seen[1]).toBe(seen[0])
  })

  it('a fila do entregador espera e tenta depois', () => {
    expect(classify(new ApiError(502, 'http_502', ''))).toBe('later')
    expect(classify(new ApiError(0, 'network', ''))).toBe('offline')
  })
})
