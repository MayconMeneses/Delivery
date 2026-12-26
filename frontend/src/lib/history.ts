// Tela Histórico: só regras de exibição e de formulário; quem decide é o servidor.

export const MAX_HISTORY_DAYS = 366

/** Mesmas regras do servidor. As datas vêm do campo de data: AAAA-MM-DD ou vazio. */
export function periodProblem(from: string, to: string): string | null {
  if (!from || !to) return 'Informe as duas datas do período.'
  const days = (Date.parse(to) - Date.parse(from)) / 86_400_000 + 1
  if (Number.isNaN(days)) return 'Data inválida.'
  if (days < 1) return 'A data inicial precisa vir antes da final.'
  if (days > MAX_HISTORY_DAYS) return 'Período de até um ano. Escolha datas mais próximas.'
  return null
}

export function pageCount(total: number, size: number): number {
  return Math.max(1, Math.ceil(total / size))
}

/** Dia e hora no fuso da loja, que pode não ser o do aparelho. */
export function dateTimeIn(iso: string, timeZone: string): string {
  return new Date(iso).toLocaleString('pt-BR', {
    timeZone, day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit',
  })
}

/** O que dizer da hora em que o pedido terminou. */
export const finishedLabel: Record<string, string> = {
  delivered: 'Entregue em',
  delivery_failed: 'Entrega não realizada em',
  cancelled: 'Cancelado em',
}

export function statusBadge(status: string): string {
  if (status === 'delivered') return 'badge-ok'
  if (status === 'cancelled' || status === 'delivery_failed') return 'badge-bad'
  return 'badge-pending'
}
