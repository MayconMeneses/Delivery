import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { backoff, connected, type LiveMessage, setSocketFactory, SILENCE_MS, subscribe } from './live'

class FakeSocket {
  static all: FakeSocket[] = []
  onopen: ((ev: Event) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null
  onclose: ((ev: CloseEvent) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  closed = false
  constructor(public url: string) { FakeSocket.all.push(this) }
  open() { this.onopen?.({} as Event) }
  send(m: object | string) { this.onmessage?.({ data: typeof m === 'string' ? m : JSON.stringify(m) } as MessageEvent) }
  close() {
    if (this.closed) return
    this.closed = true
    this.onclose?.({} as CloseEvent)
  }
}

const last = () => FakeSocket.all[FakeSocket.all.length - 1]!

beforeEach(() => {
  vi.useFakeTimers()
  FakeSocket.all = []
  vi.stubGlobal('location', { protocol: 'https:', host: 'app.exemplo' })
  setSocketFactory((u) => new FakeSocket(u))
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('canal de tempo real', () => {
  it('uma conexão por aba, repassa avisos e ignora sinal de vida e lixo', () => {
    const a: LiveMessage[] = []
    const b: LiveMessage[] = []
    const offA = subscribe((m) => a.push(m))
    const offB = subscribe((m) => b.push(m))
    expect(FakeSocket.all).toHaveLength(1)
    expect(last().url).toBe('wss://app.exemplo/api/v1/events')
    last().open()
    expect(connected.value).toBe(true)
    last().send({ v: 1, type: 'resync' })
    last().send({ v: 1, type: 'ping' })
    last().send('não é json')
    last().send({ v: 1, type: 'order.created', entity: 'order', entity_id: 'o1' })
    expect(a.map((m) => m.type)).toEqual(['resync', 'order.created'])
    expect(b).toHaveLength(2)
    offA()
    offB()
    expect(last().closed).toBe(true)
    expect(connected.value).toBe(false)
  })

  it('reconecta com espera crescente e volta a zerar quando conecta', () => {
    const off = subscribe(() => {})
    last().close()
    expect(connected.value).toBe(false)
    vi.advanceTimersByTime(backoff(0, () => 1))
    expect(FakeSocket.all).toHaveLength(2)
    last().close()
    vi.advanceTimersByTime(backoff(1, () => 0) - 1)
    expect(FakeSocket.all).toHaveLength(2) // ainda esperando
    vi.advanceTimersByTime(backoff(1, () => 1))
    expect(FakeSocket.all).toHaveLength(3)
    last().open()
    expect(connected.value).toBe(true)
    off()
  })

  it('silêncio longo derruba a conexão e reconecta', () => {
    const off = subscribe(() => {})
    const first = last()
    first.open()
    vi.advanceTimersByTime(SILENCE_MS - 1)
    first.send({ v: 1, type: 'ping' }) // sinal de vida adia
    vi.advanceTimersByTime(SILENCE_MS - 1)
    expect(first.closed).toBe(false)
    vi.advanceTimersByTime(2)
    expect(first.closed).toBe(true)
    vi.advanceTimersByTime(30_000)
    expect(FakeSocket.all.length).toBeGreaterThan(1)
    off()
  })

  it('espera nunca passa de 30 s', () => {
    for (let n = 0; n < 20; n++) expect(backoff(n, () => 1)).toBeLessThanOrEqual(30_000)
    expect(backoff(0, () => 0)).toBe(500)
  })
})
