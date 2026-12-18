// Telas do financeiro no painel (M4, parte 3c). Só regras de exibição e de formulário;
// quem decide é o servidor.

export const divergenceLabel: Record<string, string> = {
  cancelled_with_receipt: 'Cancelado com recebimento',
  failed_with_receipt: 'Insucesso com recebimento',
  received_on_paid: 'Recebido em pedido já pago',
  delivered_without_receipt: 'Entregue sem recebimento registrado',
  amount_mismatch: 'Valor recebido diferente do total',
}

/** Entrega de dinheiro com valor diferente do esperado exige observação (mesma regra do servidor). */
export function handoverProblem(amountCents: number | null, expectedCents: number, note: string): string | null {
  if (amountCents == null || !Number.isSafeInteger(amountCents) || amountCents <= 0) return 'Informe o valor entregue (maior que zero).'
  if (amountCents > 10_000_000) return 'Valor acima do limite.'
  if (amountCents !== expectedCents && !note.trim()) return 'O valor é diferente do esperado: escreva uma observação.'
  if (note.trim().length > 200) return 'Observação até 200 caracteres.'
  return null
}

/** Motivo de estorno: obrigatório, até 200 caracteres. */
export function reversalProblem(reason: string): string | null {
  const r = reason.trim()
  if (!r) return 'Informe o motivo do estorno.'
  if (r.length > 200) return 'Motivo até 200 caracteres.'
  return null
}

/** Data de hoje (AAAA-MM-DD) no fuso do aparelho, só para preencher o campo; o servidor usa o fuso da loja. */
export function todayISO(now = new Date()): string {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}-${p(now.getMonth() + 1)}-${p(now.getDate())}`
}
