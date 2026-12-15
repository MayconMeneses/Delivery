// Avisos em tempo real (§17). Uma conexão WebSocket por aba, compartilhada pelas telas.
// O aviso só diz que algo mudou; a tela recarrega pela API. Ao (re)conectar chega "resync" e a tela
// recarrega tudo. Se o canal cair, a consulta periódica volta ao intervalo normal até ele voltar.
import { onBeforeUnmount, onMounted, ref } from 'vue'

export interface LiveMessage { v: number; type: string; id?: number; entity?: string; entity_id?: string }
type Listener = (m: LiveMessage) => void

interface SocketLike {
  onopen: ((ev: Event) => void) | null
  onmessage: ((ev: MessageEvent) => void) | null
  onclose: ((ev: CloseEvent) => void) | null
  onerror: ((ev: Event) => void) | null
  close(): void
}
type SocketFactory = (url: string) => SocketLike

let factory: SocketFactory = (url) => new WebSocket(url)
/** Só para testes. */
export function setSocketFactory(f: SocketFactory) { factory = f }

export const connected = ref(false)
const listeners = new Set<Listener>()
let socket: SocketLike | null = null
let retry: ReturnType<typeof setTimeout> | undefined
let watchdog: ReturnType<typeof setTimeout> | undefined
let attempts = 0

export const SILENCE_MS = 60_000 // o servidor manda sinal de vida a cada 25 s
const MAX_BACKOFF_MS = 30_000

function url() {
  return `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/v1/events`
}

/** Espera antes da próxima tentativa: cresce até 30 s, com sorteio para as abas não voltarem juntas. */
export function backoff(n: number, rand = Math.random): number {
  const base = Math.min(MAX_BACKOFF_MS, 1000 * 2 ** Math.min(n, 5))
  return Math.round(base / 2 + rand() * (base / 2))
}

function alive() {
  clearTimeout(watchdog)
  // Silêncio longo = conexão morta sem aviso (rede trocou, aparelho dormiu): derruba e reconecta.
  watchdog = setTimeout(() => socket?.close(), SILENCE_MS)
}

function open() {
  if (socket || listeners.size === 0) return
  const s = factory(url())
  socket = s
  s.onopen = () => { attempts = 0; connected.value = true; alive() }
  s.onmessage = (ev) => {
    alive()
    let m: LiveMessage
    try { m = JSON.parse(String(ev.data)) as LiveMessage } catch { return }
    if (m.type === 'ping') return
    for (const l of listeners) l(m)
  }
  s.onerror = () => s.close()
  s.onclose = () => {
    if (socket !== s) return
    socket = null
    connected.value = false
    clearTimeout(watchdog)
    if (listeners.size === 0) return
    retry = setTimeout(open, backoff(attempts++))
  }
}

function shut() {
  clearTimeout(retry)
  clearTimeout(watchdog)
  const s = socket
  socket = null
  connected.value = false
  attempts = 0
  s?.close()
}

export function subscribe(l: Listener): () => void {
  listeners.add(l)
  open()
  return () => {
    listeners.delete(l)
    if (listeners.size === 0) shut()
  }
}

/**
 * Mantém a tela atualizada: recarrega ao receber aviso (juntando avisos em 300 ms), ao voltar para a
 * aba e periodicamente: a cada `slowMs` com o canal ativo, a cada `fastMs` sem ele.
 */
export function useLive(reload: () => void, fastMs: number, slowMs = 60_000) {
  let debounce: ReturnType<typeof setTimeout> | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let off: (() => void) | undefined
  const visible = () => document.visibilityState === 'visible'
  const soon = () => {
    clearTimeout(debounce)
    debounce = setTimeout(() => { if (visible()) reload() }, 300)
  }
  const tick = () => {
    if (visible()) reload()
    timer = setTimeout(tick, connected.value ? slowMs : fastMs)
  }
  const onVisible = () => { if (visible()) reload() }
  onMounted(() => {
    off = subscribe(soon)
    timer = setTimeout(tick, fastMs)
    document.addEventListener('visibilitychange', onVisible)
  })
  onBeforeUnmount(() => {
    off?.()
    clearTimeout(debounce)
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', onVisible)
  })
}
