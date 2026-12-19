// Posição do entregador (decisão D-09 de 2026-12-18).
// - Só envia com entrega a caminho; o servidor confere de novo (409 fora disso).
// - Envia a cada 30 s ou 100 m (o que vier primeiro); intervalo provisório, a medir num celular real.
// - Posição NÃO entra na fila offline: reenviada depois, pareceria atual. Falhou, descarta.
// - O navegador não garante envio com a tela bloqueada ou o app em segundo plano (§18).

export interface TrackingConfig {
  enabled: boolean
  send_every_seconds: number
  send_every_meters: number
  retention_days: number
}

export interface LiveCourier {
  courier_id: string
  name: string
  in_transit: number
  lat: number | null
  lng: number | null
  accuracy_m: number | null
  received_at: string | null
  age_seconds: number | null
  fresh: boolean
}

export interface TrailPoint { lat: number; lng: number; accuracy_m: number; received_at: string; device_at: string | null }
export interface Trail { date: string; timezone: string; retention_days: number; points: TrailPoint[] }

export interface Fix { lat: number; lng: number; accuracy_m: number; atMs: number }

/** O GPS só liga com o rastreamento ligado no servidor E alguma entrega a caminho. */
export function shouldTrack(cfg: TrackingConfig | null, deliveryStatuses: string[]): boolean {
  return cfg?.enabled === true && deliveryStatuses.includes('in_transit')
}

/** Distância em metros entre dois pontos (fórmula de haversine). */
export function distanceM(a: { lat: number; lng: number }, b: { lat: number; lng: number }): number {
  const r = 6371000
  const rad = (d: number) => (d * Math.PI) / 180
  const dLat = rad(b.lat - a.lat)
  const dLng = rad(b.lng - a.lng)
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(rad(a.lat)) * Math.cos(rad(b.lat)) * Math.sin(dLng / 2) ** 2
  return 2 * r * Math.asin(Math.sqrt(h))
}

/** Regra do intervalo: envia o primeiro ponto, e depois a cada everyS segundos ou everyM metros. */
export function shouldSend(last: Fix | null, next: Fix, everyS: number, everyM: number): boolean {
  if (!last) return true
  return next.atMs - last.atMs >= everyS * 1000 || distanceM(last, next) >= everyM
}

/** Leitura do GPS mais velha que isto não é enviada pelo relógio (o GPS parou de atualizar). */
export const MAX_FIX_AGE_MS = 60_000

export type TrackerState = 'starting' | 'sending' | 'denied' | 'unsupported' | 'unavailable'

export interface TrackerOptions {
  everyS: number
  everyM: number
  send: (f: Fix) => Promise<unknown>
  onState: (s: TrackerState) => void
  /** Para teste; no app é navigator.geolocation, Date.now e setInterval. */
  geo?: Geolocation
  now?: () => number
  every?: (fn: () => void, ms: number) => () => void
}

/**
 * Liga o envio da posição; devolve a função que desliga. Lê o GPS continuamente e envia pela
 * regra do intervalo. Um relógio reenvia a última leitura quando o aparelho está parado
 * (o GPS não avisa sem movimento), mas só se a leitura for recente.
 */
export function startTracker(o: TrackerOptions): () => void {
  const geo = 'geo' in o ? o.geo : (typeof navigator !== 'undefined' ? navigator.geolocation : undefined)
  const now = o.now ?? Date.now
  const every = o.every ?? ((fn, ms) => { const id = setInterval(fn, ms); return () => clearInterval(id) })
  if (!geo) {
    o.onState('unsupported')
    return () => {}
  }
  let stopped = false
  let sent: Fix | null = null
  let latest: Fix | null = null
  let inFlight = false
  const trySend = (f: Fix, at: number) => {
    if (stopped || inFlight) return
    if (!shouldSend(sent, { ...f, atMs: at }, o.everyS, o.everyM)) return
    inFlight = true
    sent = { ...f, atMs: at }
    o.send(f)
      .then(() => { if (!stopped) o.onState('sending') })
      .catch(() => { /* sem fila: a próxima leitura tenta de novo */ })
      .finally(() => { inFlight = false })
  }
  o.onState('starting')
  const id = geo.watchPosition(
    (p) => {
      latest = { lat: p.coords.latitude, lng: p.coords.longitude, accuracy_m: p.coords.accuracy, atMs: p.timestamp || now() }
      trySend(latest, now())
    },
    (e) => {
      if (stopped) return
      o.onState(e.code === e.PERMISSION_DENIED ? 'denied' : 'unavailable')
    },
    { enableHighAccuracy: true, maximumAge: 0, timeout: 30_000 },
  )
  const stopClock = every(() => {
    const t = now()
    if (latest && t - latest.atMs <= MAX_FIX_AGE_MS) trySend(latest, t)
  }, o.everyS * 1000)
  return () => {
    stopped = true
    stopClock()
    geo.clearWatch(id)
  }
}

/** Idade da posição, para a tela do despachante. */
export function ageText(seconds: number | null): string {
  if (seconds === null) return 'sem posição ainda'
  if (seconds < 60) return 'agora há pouco'
  const min = Math.floor(seconds / 60)
  if (min < 60) return `há ${min} min`
  const h = Math.floor(min / 60)
  return `há ${h} h${min % 60 ? ` ${min % 60} min` : ''}`
}
