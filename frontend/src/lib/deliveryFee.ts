// Sugestão da taxa de entrega (D-13): o sistema sugere, quem atende decide.
import { formatCents, parseReais } from './format'

/** Mesmo teto do servidor: acima disso é quase certo que foi erro de digitação. */
export const MAX_FEE_CENTS = 100_000

export const feeText = (cents: number) => (cents / 100).toFixed(2).replace('.', ',')

/**
 * Valor do campo quando chega a sugestão de um endereço. Só mexe no que o próprio sistema
 * preencheu (auto): valor digitado pela pessoa nunca é trocado.
 */
export function nextFee(current: string, auto: string, suggested: number | null): { fee: string; auto: string } {
  if (current.trim() !== '' && current !== auto) return { fee: current, auto: '' }
  const text = suggested === null ? '' : feeText(suggested)
  return { fee: text, auto: text }
}

/** Aviso abaixo do campo da taxa. */
export function feeHint(place: string, suggested: number | null, chargedCents: number | null): string {
  if (suggested === null) {
    return place.trim() === ''
      ? 'Endereço sem bairro: sem sugestão. Digite a taxa.'
      : `${place.trim()} não tem preço na tabela. Digite a taxa.`
  }
  if (chargedCents !== null && chargedCents !== suggested) return `A tabela sugere ${formatCents(suggested)} para ${place.trim()}.`
  return `Sugerida pela tabela para ${place.trim()}. Você pode mudar.`
}

/** Problema ao pôr preço num lugar; '' quando está certo. */
export function feeProblem(place: string, city: string, text: string): string {
  if (!place.trim() || !city.trim()) return 'Informe o bairro ou localidade e a cidade.'
  const cents = parseReais(text)
  if (cents === null) return 'Informe a taxa em reais. Para entrega grátis, escreva 0,00.'
  if (cents > MAX_FEE_CENTS) return 'A taxa vai até R$ 1.000,00.'
  return ''
}
