// Aviso da assinatura no painel (D-08). O cálculo é do servidor; aqui só se escolhe o texto.

export interface Subscription {
  status: 'trial' | 'active' | 'grace' | 'blocked'
  paid: boolean
  covered_until: string // AAAA-MM-DD, último dia coberto (fuso da loja)
  grace_until: string
  today: string
  days_left: number
  price_cents: number | null
}

export interface Notice { level: 'info' | 'warn' | 'error'; text: string }

/** "2027-01-10" -> "10/01", sem passar por fuso (a data já vem no calendário da loja). */
export function dayMonth(iso: string): string {
  const [, m, d] = iso.split('-')
  return `${d}/${m}`
}

/** Dia seguinte a uma data AAAA-MM-DD (calendário puro). */
export function nextDay(iso: string): string {
  const [y = 0, m = 1, d = 1] = iso.split('-').map(Number)
  const t = new Date(Date.UTC(y, m - 1, d + 1))
  return t.toISOString().slice(0, 10)
}

export const TRIAL_WARN_DAYS = 7

export function subscriptionNotice(s: Subscription | null): Notice | null {
  if (!s) return null
  if (s.status === 'blocked') {
    return { level: 'error', text: 'Assinatura vencida: pedidos novos estão bloqueados. Pedidos em andamento, consultas e o financeiro continuam. Assim que o pagamento for registrado, tudo volta na hora.' }
  }
  if (s.status === 'grace') {
    return { level: 'warn', text: `${s.paid ? 'O pagamento venceu' : 'O teste grátis acabou'} em ${dayMonth(s.covered_until)}. Pedidos novos serão bloqueados a partir de ${dayMonth(nextDay(s.grace_until))}; o que já estiver em andamento continua.` }
  }
  if (s.status === 'trial' && s.days_left <= TRIAL_WARN_DAYS) {
    return { level: 'info', text: `Teste grátis até ${dayMonth(s.covered_until)}. Para continuar depois disso, combine o pagamento com o suporte.` }
  }
  return null
}
