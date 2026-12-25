import { ApiError } from './api'

/** Texto do erro para a pessoa: sem o nome técnico da categoria na frente, com maiúscula e ponto. */
export function plainError(e: unknown): string {
  if (!(e instanceof Error)) return 'Falha inesperada.'
  if (e instanceof ApiError && e.isNetwork) return e.message
  if (e instanceof ApiError && e.status === 429) {
    return `Muitas tentativas. Aguarde cerca de ${Math.max(1, Math.ceil((e.retryAfter ?? 60) / 60))} min e tente de novo.`
  }
  const text = e.message.replace(/^(dados inválidos|conflito de estado ou versão|não encontrado|acesso negado|proibido): /, '')
  return text.charAt(0).toUpperCase() + text.slice(1) + (/[.!?]$/.test(text) ? '' : '.')
}
