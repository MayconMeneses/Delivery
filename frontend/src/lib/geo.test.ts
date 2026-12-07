import { describe, expect, it } from 'vitest'
import { GeoError, readDoorPoint } from './geo'

function fakeGeo(result: { ok?: { lat: number; lng: number; acc: number }; code?: number }, seen?: PositionOptions[]): Geolocation {
  return {
    getCurrentPosition(ok: PositionCallback, fail?: PositionErrorCallback | null, opts?: PositionOptions) {
      seen?.push(opts ?? {})
      if (result.ok) {
        ok({ coords: { latitude: result.ok.lat, longitude: result.ok.lng, accuracy: result.ok.acc } } as GeolocationPosition)
      } else {
        fail?.({ code: result.code ?? 2, message: 'x' } as GeolocationPositionError)
      }
    },
  } as unknown as Geolocation
}

describe('readDoorPoint', () => {
  it('devolve lat/lng na ordem certa e pede leitura nova, precisa', async () => {
    const seen: PositionOptions[] = []
    const p = await readDoorPoint(fakeGeo({ ok: { lat: -4.4, lng: -40.9, acc: 7.26 } }, seen))
    expect(p).toEqual({ lat: -4.4, lng: -40.9, accuracy_m: 7.3 })
    expect(seen[0]).toMatchObject({ enableHighAccuracy: true, maximumAge: 0 })
  })
  it.each([[1, 'denied'], [3, 'timeout'], [2, 'unavailable']])('erro %i vira %s', async (code, reason) => {
    await expect(readDoorPoint(fakeGeo({ code }))).rejects.toMatchObject({ reason })
  })
  it('recusa GPS impreciso demais', async () => {
    await expect(readDoorPoint(fakeGeo({ ok: { lat: 0, lng: 0, acc: 2500 } }))).rejects.toMatchObject({ reason: 'too_imprecise' })
  })
  it('sem geolocalização no aparelho', async () => {
    const err = await readDoorPoint(undefined).catch((e) => e)
    expect(err).toBeInstanceOf(GeoError)
    expect(err.reason).toBe('unsupported')
  })
})
