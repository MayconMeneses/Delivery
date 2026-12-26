import { ref } from 'vue'
import { api, ApiError, type Me } from './api'

export const me = ref<Me | null>(null)
/** true quando a sessão veio da cópia do aparelho porque não deu para falar com o servidor. */
export const sessionOffline = ref(false)

// Cópia da última sessão (ids, perfil e permissões; nada de senha ou token), para o entregador
// abrir o app sem rede. O servidor continua decidindo tudo quando a conexão volta.
const ME_KEY = 'delivery-me'

function remember(m: Me | null) {
  try {
    if (m) localStorage.setItem(ME_KEY, JSON.stringify(m))
    else localStorage.removeItem(ME_KEY)
  } catch { /* sem armazenamento: segue sem cópia */ }
}

function remembered(): Me | null {
  try {
    const raw = localStorage.getItem(ME_KEY)
    return raw ? (JSON.parse(raw) as Me) : null
  } catch {
    return null
  }
}

/** Carrega a sessão atual; null se não houver sessão válida. Sem rede ou com o servidor fora, usa a última sessão do aparelho. */
export async function loadMe(): Promise<Me | null> {
  try {
    me.value = await api.me()
    sessionOffline.value = false
    remember(me.value)
  } catch (e) {
    if (e instanceof ApiError && e.isUnauthenticated) {
      me.value = null
      remember(null)
    } else if (e instanceof ApiError && e.isNetwork && remembered()) {
      me.value = remembered()
      sessionOffline.value = true
    } else throw e
  }
  return me.value
}

/** Ao sair: esquece a sessão guardada no aparelho. */
export function forgetSession() {
  me.value = null
  sessionOffline.value = false
  remember(null)
}

export function can(action: string): boolean {
  return me.value?.permissions.includes(action) ?? false
}

export function homeFor(role: string | undefined): string {
  return role === 'courier' ? '/entregador' : '/painel'
}
