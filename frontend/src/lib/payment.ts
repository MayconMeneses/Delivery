// O que o entregador recebeu ao concluir a entrega (M4, financeiro; dossiê D-07).
// O app só anota: não processa pagamento. Valores sempre em centavos inteiros.
//
// validatePayment tem as mesmas regras do servidor (backend/internal/finance), conferidas pelos
// mesmos casos (backend/api/payment-validation-cases.json). Se o app aceitasse algo que o
// servidor recusa, a conclusão iria para a fila e voltaria recusada depois, sem rede.

export type PaymentMethod = 'cash' | 'card' | 'pix'

export interface Payment {
  method: PaymentMethod
  amount_cents: number
  tendered_cents?: number
}

export const MAX_CENTS = 10_000_000

export const methodLabel: Record<PaymentMethod, string> = { cash: 'Dinheiro', card: 'Cartão', pix: 'Pix' }

/** Mensagem do problema, ou null se o recebimento estiver bem formado. */
export function validatePayment(p: { method: string; amount_cents: number; tendered_cents?: number | null }): string | null {
  if (!(p.method in methodLabel)) return 'Escolha a forma de recebimento.'
  if (!Number.isSafeInteger(p.amount_cents) || p.amount_cents <= 0 || p.amount_cents > MAX_CENTS) {
    return 'Informe o valor recebido (maior que zero).'
  }
  if (p.tendered_cents != null) {
    if (p.method !== 'cash') return 'Valor entregue pelo cliente só vale para dinheiro.'
    if (!Number.isSafeInteger(p.tendered_cents) || p.tendered_cents < p.amount_cents || p.tendered_cents > MAX_CENTS) {
      return 'O valor que o cliente deu não pode ser menor que o recebido.'
    }
  }
  return null
}

/** Forma de recebimento sugerida a partir da forma combinada no pedido. */
export function suggestedMethod(orderMethod: string): PaymentMethod {
  if (orderMethod === 'card_on_delivery') return 'card'
  if (orderMethod === 'pix') return 'pix'
  return 'cash'
}

/** Quanto falta receber do pedido (nunca negativo). */
export function remaining(totalCents: number, receivedCents: number): number {
  return Math.max(0, totalCents - receivedCents)
}

/** Precisa cobrar na porta? Pedido pago na criação ou já quitado pela loja, não. */
export function needsCollection(t: { payment_status: string; payment_method: string; total_cents: number; received_cents?: number }): boolean {
  if (t.payment_status === 'paid' || t.payment_method === 'prepaid') return false
  return remaining(t.total_cents, t.received_cents ?? 0) > 0
}
