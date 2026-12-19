import { describe, expect, it, vi } from 'vitest'
import { ageText, distanceM, MAX_FIX_AGE_MS, shouldSend, shouldTrack, startTracker, type Fix, type TrackerState } from './tracking'

const flush = () => new Promise((r) => setTimeout(r, 0))
const at = (lat: number, lng: number, atMs: number): Fix => ({ lat, lng, accuracy_m: 10, atMs })

function fakeGeo() {
  let ok: PositionCallback | null = null
  let fail: PositionErrorCallback | null | undefined = null
  const geo = {
    watchPosition: vi.fn((s: PositionCallback, e?: PositionErrorCallback | null) => { ok = s; fail = e; return 7 }),
    clearWatch: vi.fn(),
    getCurrentPosition: vi.fn(),
  } as unknown as Geolocation & { clearWatch: ReturnType<typeof vi.fn> }
  const move = (lat: number, lng: number, timestamp: number) =>
    ok!({ coords: { latitude: lat, longitude: lng, accuracy: 10 }, timestamp } as unknown as GeolocationPosition)
  const deny = () => fail!({ code: 1, PERMISSION_DENIED: 1 } as unknown as GeolocationPositionError)
  return { geo, move, deny }
}

describe('posição do entregador', () => {
  it('GPS só com rastreamento ligado e entrega a caminho', () => {
    const on = { enabled: true, send_every_seconds: 30, send_every_meters: 100, retention_days: 30 }
    expect(shouldTrack(on, ['picked_up', 'in_transit'])).toBe(true)
    expect(shouldTrack({ ...on, enabled: false }, ['in_transit'])).toBe(false)
    expect(shouldTrack(null, ['in_transit'])).toBe(false)
    expect(shouldTrack(on, ['picked_up', 'assigned'])).toBe(false)
    expect(shouldTrack(on, [])).toBe(false)
  })

  it('distância em metros', () => {
    expect(distanceM({ lat: -4.41, lng: -40.9 }, { lat: -4.41, lng: -40.9 })).toBe(0)
    const d = distanceM({ lat: -4.41, lng: -40.9 }, { lat: -4.409, lng: -40.9 }) // 0,001° ≈ 111 m
    expect(d).toBeGreaterThan(105)
    expect(d).toBeLessThan(117)
  })

  it('envia a cada 30 s ou 100 m, o que vier primeiro', () => {
    const first = at(-4.41, -40.9, 0)
    expect(shouldSend(null, first, 30, 100)).toBe(true)
    expect(shouldSend(first, at(-4.41, -40.9, 29_999), 30, 100)).toBe(false)
    expect(shouldSend(first, at(-4.41, -40.9, 30_000), 30, 100)).toBe(true)
    expect(shouldSend(first, at(-4.4095, -40.9, 5_000), 30, 100)).toBe(false) // ~55 m
    expect(shouldSend(first, at(-4.409, -40.9, 5_000), 30, 100)).toBe(true) // ~111 m
  })

  it('segue a regra, não guarda o que falhou e para quando desliga', async () => {
    const { geo, move } = fakeGeo()
    let t = 1_000_000
    let tick: () => void = () => {}
    const sent: Fix[] = []
    let fail = false
    const states: TrackerState[] = []
    const stop = startTracker({
      everyS: 30, everyM: 100, geo, now: () => t,
      every: (fn) => { tick = fn; return () => { tick = () => {} } },
      send: async (f) => { sent.push(f); if (fail) throw new Error('sem rede') },
      onState: (s) => states.push(s),
    })
    move(-4.41, -40.9, t)
    await flush()
    expect(sent.length).toBe(1)
    expect(states).toContain('sending')
    t += 5_000; move(-4.4101, -40.9, t) // 11 m, 5 s: não envia
    t += 26_000; tick() // 31 s depois do envio, parado: o relógio reenvia a leitura recente
    await flush()
    expect(sent.length).toBe(2)
    // Falha de rede: não entra em fila; nada é reenviado depois só por ter falhado.
    fail = true
    t += 31_000; move(-4.4102, -40.9, t)
    await flush()
    expect(sent.length).toBe(3)
    fail = false
    t += MAX_FIX_AGE_MS + 31_000; tick() // GPS parou: leitura velha não vai pelo relógio
    await flush()
    expect(sent.length).toBe(3)
    stop()
    expect(geo.clearWatch).toHaveBeenCalledWith(7)
    t += 60_000; move(-4.5, -40.9, t)
    await flush()
    expect(sent.length).toBe(3)
  })

  it('avisa quando a localização é negada ou não existe', () => {
    const { geo, deny } = fakeGeo()
    const states: TrackerState[] = []
    startTracker({ everyS: 30, everyM: 100, geo, send: async () => {}, onState: (s) => states.push(s), every: () => () => {} })
    deny()
    expect(states.at(-1)).toBe('denied')
    const none: TrackerState[] = []
    startTracker({ everyS: 30, everyM: 100, geo: undefined, send: async () => {}, onState: (s) => none.push(s) })
    expect(none).toEqual(['unsupported'])
  })

  it('idade da posição sempre visível', () => {
    expect(ageText(null)).toBe('sem posição ainda')
    expect(ageText(20)).toBe('agora há pouco')
    expect(ageText(240)).toBe('há 4 min')
    expect(ageText(299)).toBe('há 4 min')
    expect(ageText(3900)).toBe('há 1 h 5 min')
  })
})
