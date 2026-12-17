// Liga a fila offline à tela do entregador: estado reativo, envio automático e cópia local
// das entregas para consultar sem rede.
import { ref } from 'vue'
import { api, type CourierTask } from './api'
import { type Command, flush, makeCommand, type Step, type Store, TTL_MS, type Who } from './offlineQueue'
import type { Payment } from './payment'
import { deviceStore } from './queueStore'

const { store, persistent } = deviceStore()
export const queuePersistent = persistent
export const commands = ref<Command[]>([])
export const offline = ref(false)
export const needsLogin = ref(false)

let who: Who | null = null
let flushing: Promise<void> | null = null

async function refresh() {
  commands.value = who ? (await store.all()).filter((c) => c.userId === who!.userId) : []
}

/** Passo pronto para o servidor: a chave de idempotência é o id do comando. */
export function send(c: Command): Promise<unknown> {
  const body: Record<string, unknown> = { expected_version: c.expectedVersion, device_at: c.deviceAt }
  if (c.step === 'fail') body.reason = c.reason
  if (c.step === 'complete' && c.payment) body.payment = c.payment
  return api.courierStep(c.deliveryId, c.step, body, c.id)
}

export async function startQueue(user: Who) {
  who = user
  needsLogin.value = false
  await refresh()
}

export function stopQueue() {
  who = null
  commands.value = []
}

/** Envia o que estiver pendente. Chamadas simultâneas esperam a mesma rodada. */
export function sync(): Promise<void> {
  if (!who) return Promise.resolve()
  flushing ??= (async () => {
    try {
      const r = await flush(store, who!, send, () => Date.now())
      offline.value = r.offline
      needsLogin.value = r.needsLogin
    } finally {
      await refresh()
      flushing = null
    }
  })()
  return flushing
}

/** Quanto a tela espera pelo envio antes de mostrar "registrado no aparelho". */
export const RECORD_WAIT_MS = 4000

/** Registra o passo no aparelho e já tenta enviar, sem prender a tela se a rede estiver lenta. */
export async function record(deliveryId: string, step: Step, serverVersion: number, reason?: string, payment?: Payment) {
  if (!who) throw new Error('sessão não carregada')
  await store.put(makeCommand(await store.all(), who, deliveryId, step, serverVersion, Date.now(), reason, payment))
  await refresh()
  await Promise.race([sync(), new Promise((r) => setTimeout(r, RECORD_WAIT_MS))])
}

/** O entregador leu a recusa: tira o aviso da tela. */
export async function dismiss(id: string) {
  await store.remove(id)
  await refresh()
}

export const unsent = () => commands.value.filter((c) => c.state === 'pending')

/** Ao sair: apaga do aparelho a fila e a cópia das entregas deste usuário. */
export async function discardAll(target: Store = store) {
  if (who) {
    for (const c of await target.all()) if (c.userId === who.userId) await target.remove(c.id)
    localStorage.removeItem(tasksKey(who.userId))
  }
  stopQueue()
}

// Cópia local da lista de entregas (só o necessário para trabalhar sem rede), com validade.
const tasksKey = (userId: string) => `delivery-tasks:${userId}`

export function saveTasks(userId: string, tasks: CourierTask[]) {
  try {
    localStorage.setItem(tasksKey(userId), JSON.stringify({ savedMs: Date.now(), tasks }))
  } catch { /* armazenamento cheio ou bloqueado: segue sem cópia */ }
}

export function loadTasks(userId: string, now = Date.now()): { tasks: CourierTask[]; savedMs: number } | null {
  try {
    const raw = localStorage.getItem(tasksKey(userId))
    if (!raw) return null
    const v = JSON.parse(raw) as { savedMs: number; tasks: CourierTask[] }
    if (now - v.savedMs > TTL_MS) {
      localStorage.removeItem(tasksKey(userId))
      return null
    }
    return v
  } catch {
    return null
  }
}
