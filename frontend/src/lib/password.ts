import { ApiError } from './api'

/** Mesmo mínimo do servidor (backend/internal/access/password.go), que é quem decide. */
export const MIN_PASSWORD = 10

/** Primeiro problema do formulário, ou '' se dá para enviar. */
export function passwordProblem(current: string, next: string, repeat: string): string {
  if (!current) return 'Informe a senha atual.'
  // Conta caracteres como o servidor (um emoji vale um, não dois).
  if ([...next].length < MIN_PASSWORD) return `A senha nova precisa ter pelo menos ${MIN_PASSWORD} caracteres.`
  if (next === current) return 'A senha nova precisa ser diferente da atual.'
  if (next !== repeat) return 'As duas senhas novas não são iguais.'
  return ''
}

export function passwordError(e: unknown): string {
  if (!(e instanceof ApiError)) return 'Não foi possível trocar a senha agora.'
  // A resposta pode ter se perdido depois de a troca valer; nesse caso a sessão antiga já caiu.
  if (e.isNetwork) return 'Sem conexão: não deu para confirmar a troca. Tente de novo; se voltar para a tela de entrada, entre com a senha nova.'
  if (e.status === 429) return `Muitas tentativas. Aguarde cerca de ${Math.max(1, Math.ceil((e.retryAfter ?? 60) / 60))} min e tente de novo.`
  const text = e.message.replace(/^dados inválidos: /, '')
  return text.charAt(0).toUpperCase() + text.slice(1) + (/[.!?]$/.test(text) ? '' : '.')
}
