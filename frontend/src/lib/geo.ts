/** Um ponto lido do GPS do aparelho, uma única vez (não é rastreamento). */
export interface DoorPoint { lat: number; lng: number; accuracy_m: number }

export type GeoFailure = 'unsupported' | 'denied' | 'timeout' | 'unavailable' | 'too_imprecise'

export class GeoError extends Error {
  constructor(public readonly reason: GeoFailure) {
    super(geoMessage(reason))
  }
}

/** Mesmo limite do servidor: acima disso o ponto não ajuda a achar a porta. */
export const MAX_ACCURACY_M = 1000
/** Acima disso, avisar que o ponto pode estar longe da porta. */
export const WEAK_ACCURACY_M = 50

export function geoMessage(r: GeoFailure): string {
  switch (r) {
    case 'unsupported': return 'Este aparelho ou navegador não fornece localização.'
    case 'denied': return 'A localização foi negada. Libere nas configurações do navegador para usar este botão.'
    case 'timeout': return 'O GPS demorou demais. Tente de novo ao ar livre.'
    case 'too_imprecise': return `GPS impreciso demais (mais de ${MAX_ACCURACY_M} m). Tente de novo ao ar livre.`
    default: return 'Não foi possível ler a localização agora.'
  }
}

/**
 * Lê UMA posição, com alta precisão e sem reaproveitar leitura antiga.
 * O parâmetro geo existe para teste; no app é navigator.geolocation.
 */
export function readDoorPoint(
  geo: Geolocation | undefined = typeof navigator !== 'undefined' ? navigator.geolocation : undefined,
  timeoutMs = 20000,
): Promise<DoorPoint> {
  return new Promise((resolve, reject) => {
    if (!geo) return reject(new GeoError('unsupported'))
    geo.getCurrentPosition(
      (p) => {
        const acc = p.coords.accuracy
        if (!(acc > 0) || acc > MAX_ACCURACY_M) return reject(new GeoError('too_imprecise'))
        resolve({ lat: p.coords.latitude, lng: p.coords.longitude, accuracy_m: Math.round(acc * 10) / 10 })
      },
      (e) => reject(new GeoError(e.code === 1 ? 'denied' : e.code === 3 ? 'timeout' : 'unavailable')),
      { enableHighAccuracy: true, timeout: timeoutMs, maximumAge: 0 },
    )
  })
}
