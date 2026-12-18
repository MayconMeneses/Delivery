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

export const payKindLabel: Record<string, string> = {
  none: 'Sem cálculo (pago fora do sistema)',
  per_delivery: 'Valor fixo por entrega',
  daily_plus_per_delivery: 'Diária + valor por entrega',
}

export const MAX_PAY_CENTS = 100_000

/** Mesmas regras do servidor (finance.ValidateRule). */
export function payRuleProblem(kind: string, perDelivery: number | null, daily: number | null): string | null {
  const p = perDelivery ?? 0
  const d = daily ?? 0
  if (!(kind in payKindLabel)) return 'Escolha a forma de pagamento.'
  if (perDelivery === null && kind !== 'none') return 'Valor por entrega inválido. Use, por exemplo, 5,00.'
  if (daily === null && kind === 'daily_plus_per_delivery') return 'Diária inválida. Use, por exemplo, 30,00.'
  if (p < 0 || d < 0 || p > MAX_PAY_CENTS || d > MAX_PAY_CENTS) return 'Valores entre zero e R$ 1.000,00.'
  if (kind === 'per_delivery' && p === 0) return 'Informe o valor por entrega.'
  if (kind === 'daily_plus_per_delivery' && (p === 0 || d === 0)) return 'Informe a diária e o valor por entrega.'
  return null
}

/** Valores enviados para cada forma (o que não se aplica vai zerado). */
export function payRuleBody(kind: string, perDelivery: number | null, daily: number | null): { per: number; daily: number } {
  if (kind === 'none') return { per: 0, daily: 0 }
  if (kind === 'per_delivery') return { per: perDelivery ?? 0, daily: 0 }
  return { per: perDelivery ?? 0, daily: daily ?? 0 }
}

/** Valor da viagem sem sucesso: obrigatório, maior que zero, até o limite. */
export function tripPayProblem(amount: number | null, reason: string): string | null {
  if (amount === null || !Number.isSafeInteger(amount) || amount <= 0 || amount > MAX_PAY_CENTS) return 'Informe o valor da viagem (até R$ 1.000,00).'
  return reversalProblem(reason)?.replace('estorno', 'pagamento da viagem') ?? null
}
