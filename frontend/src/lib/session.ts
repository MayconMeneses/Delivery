import { ref } from 'vue'
import { api, ApiError, type Me } from './api'

export const me = ref<Me | null>(null)

/** Carrega a sessão atual; null se não houver sessão válida. */
export async function loadMe(): Promise<Me | null> {
  try {
    me.value = await api.me()
  } catch (e) {
    if (e instanceof ApiError && e.isUnauthenticated) me.value = null
    else throw e
  }
  return me.value
}

export function can(action: string): boolean {
  return me.value?.permissions.includes(action) ?? false
}

export function homeFor(role: string | undefined): string {
  return role === 'courier' ? '/entregador' : '/painel'
}
