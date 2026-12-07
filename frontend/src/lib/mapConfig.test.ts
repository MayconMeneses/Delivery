import { describe, expect, it } from 'vitest'
import { defaultView, mapKey, roundCoord, tileUrl, validLatLng } from './mapConfig'

describe('configuração do mapa', () => {
  it('chave vem do ambiente e pode faltar', () => {
    expect(mapKey({})).toBe('')
    expect(mapKey({ VITE_GEOAPIFY_KEY: '  abc ' })).toBe('abc')
  })

  it('endereço das imagens do mapa', () => {
    expect(tileUrl('k&1', false)).toBe('https://maps.geoapify.com/v1/tile/osm-bright/{z}/{x}/{y}.png?apiKey=k%261')
    expect(tileUrl('k', true)).toContain('{y}@2x.png?apiKey=k')
  })

  it('centro padrão configurável, com volta ao Brasil se inválido', () => {
    expect(defaultView({ VITE_MAP_DEFAULT_CENTER: '-4.4, -40.9, 14' })).toEqual({ lat: -4.4, lng: -40.9, zoom: 14 })
    for (const bad of ['', 'x,y,z', '-4,-40', '-4,-40,2', '-4,-40,14.5', '95,0,10']) {
      expect(defaultView({ VITE_MAP_DEFAULT_CENTER: bad }).zoom).toBe(4)
    }
  })

  it('coordenadas válidas e arredondadas', () => {
    expect(validLatLng(-4.4, -40.9)).toBe(true)
    expect(validLatLng(null, -40.9)).toBe(false)
    expect(validLatLng(91, 0)).toBe(false)
    expect(validLatLng(Number.NaN, 0)).toBe(false)
    expect(roundCoord(-4.40123456789)).toBe(-4.401235)
  })
})
