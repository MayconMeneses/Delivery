const brl = new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'BRL' })

/** Exibe centavos como reais. Só para exibição; cálculos ficam em centavos inteiros. */
export function formatCents(cents: number): string {
  return brl.format(cents / 100)
}

/**
 * Converte o texto digitado ("45,90", "45.90", "1.234,50", "R$ 7") em centavos inteiros,
 * sem passar por ponto flutuante. Devolve null se o texto não for um valor válido.
 */
export function parseReais(input: string): number | null {
  const s = input.replace(/R\$/i, '').replace(/\s/g, '')
  if (s === '' || s.startsWith('-')) return null
  const lastComma = s.lastIndexOf(',')
  const lastDot = s.lastIndexOf('.')
  let decimalSep = ''
  if (lastComma >= 0 && lastComma > lastDot) decimalSep = ','
  else if (lastDot >= 0 && s.length - lastDot - 1 <= 2 && lastComma < 0) decimalSep = '.'
  let intPart = s
  let frac = ''
  if (decimalSep) {
    const i = s.lastIndexOf(decimalSep)
    intPart = s.slice(0, i)
    frac = s.slice(i + 1)
  }
  // Milhar só com ponto em grupos de 3 ("1.234.567"); vírgula só como separador decimal.
  if (/[.,]/.test(intPart)) {
    if (decimalSep === '.' || !/^\d{1,3}(\.\d{3})+$/.test(intPart)) return null
    intPart = intPart.replace(/\./g, '')
  }
  if (!/^\d*$/.test(intPart) || !/^\d{0,2}$/.test(frac) || intPart + frac === '') return null
  const cents = Number(intPart || '0') * 100 + Number(frac.padEnd(2, '0') || '0')
  return Number.isSafeInteger(cents) ? cents : null
}

export function shortId(id: string): string {
  return '#' + id.slice(0, 6).toUpperCase()
}

export function addressLine(a: { street: string; number?: string; complement?: string; district?: string; city?: string }): string {
  const first = [a.street, a.number].filter(Boolean).join(', ')
  return [first, a.complement, a.district, a.city].filter(Boolean).join(' · ')
}

export function timeHM(d: Date): string {
  return d.toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })
}
