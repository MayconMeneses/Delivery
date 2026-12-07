// Mapa de fundo da Geoapify (decisão D-03, 2026-12-07): dados OpenStreetMap, só imagem.
// O sistema não usa geocodificação externa aqui: o mapa serve para a pessoa marcar a porta
// e conferir os pontos dos entregadores.
//
// A chave vem de VITE_GEOAPIFY_KEY (arquivo frontend/.env.local, fora do Git). Como toda chave
// de mapa no navegador, ela é visível para quem abre a página: restrinja-a ao domínio do
// sistema no painel da Geoapify. Sem chave, as telas continuam funcionando sem mapa.

export interface MapView { lat: number; lng: number; zoom: number }

/** Atribuição exigida (texto do exemplo oficial de Leaflet da Geoapify). */
export const MAP_ATTRIBUTION =
  'Powered by <a href="https://www.geoapify.com/" target="_blank" rel="noopener noreferrer">Geoapify</a> | ' +
  '<a href="https://openmaptiles.org/" target="_blank" rel="noopener noreferrer">© OpenMapTiles</a> ' +
  '<a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener noreferrer">© OpenStreetMap</a> contributors'

export const MAP_MAX_ZOOM = 20
/** Zoom ao abrir num ponto conhecido: dá para ver a casa. */
export const POINT_ZOOM = 18

/** Brasil inteiro: usado só quando não há ponto nem centro configurado. Não é dado, só enquadramento. */
const BRAZIL: MapView = { lat: -14.2, lng: -51.9, zoom: 4 }

export function mapKey(env: Record<string, string | undefined> = import.meta.env): string {
  return (env.VITE_GEOAPIFY_KEY ?? '').trim()
}

export function tileUrl(key: string, retina: boolean): string {
  const suffix = retina ? '@2x.png' : '.png'
  return `https://maps.geoapify.com/v1/tile/osm-bright/{z}/{x}/{y}${suffix}?apiKey=${encodeURIComponent(key)}`
}

/** VITE_MAP_DEFAULT_CENTER="lat,lng,zoom" (ex.: o centro da cidade da loja). Inválido = Brasil. */
export function defaultView(env: Record<string, string | undefined> = import.meta.env): MapView {
  const parts = (env.VITE_MAP_DEFAULT_CENTER ?? '').split(',').map((p) => Number(p.trim()))
  const [lat, lng, zoom] = parts
  if (parts.length === 3 && validLatLng(lat, lng) && Number.isInteger(zoom) && zoom! >= 3 && zoom! <= MAP_MAX_ZOOM) {
    return { lat: lat!, lng: lng!, zoom: zoom! }
  }
  return BRAZIL
}

export function validLatLng(lat: number | null | undefined, lng: number | null | undefined): boolean {
  return typeof lat === 'number' && typeof lng === 'number' && Number.isFinite(lat) && Number.isFinite(lng) &&
    lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180
}

/** Arredonda para 6 casas (~10 cm): mais que isso é ruído do clique, não precisão. */
export function roundCoord(n: number): number {
  return Math.round(n * 1e6) / 1e6
}
