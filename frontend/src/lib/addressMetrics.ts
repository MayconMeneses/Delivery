import type { AddressMetrics, PrecisionCounts } from './api'

// Frases simples para o relatório de qualidade dos endereços. Só contagens e metros:
// nada aqui é "percentual de confiança" (seção 13 exige critério documentado para isso).

export const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

export function meters(m: number): string {
  return m < 1000 ? `${Math.round(m)} m` : `${(m / 1000).toFixed(1).replace('.', ',')} km`
}

export function sourceLine(r: AddressMetrics): string {
  const a = r.addresses
  if (a.total === 0) return 'Nenhum endereço novo no período.'
  const parts = [
    plural(a.by_source.lai, 'escolhido na busca', 'escolhidos na busca'),
    plural(a.by_source.manual, 'digitado à mão', 'digitados à mão'),
  ]
  if (a.by_source.correction) parts.push(plural(a.by_source.correction, 'de correção da loja', 'de correções da loja'))
  if (a.by_source.provider) parts.push(plural(a.by_source.provider, 'do fornecedor de mapas', 'do fornecedor de mapas'))
  return `${plural(a.total, 'endereço novo', 'endereços novos')}: ${parts.join(', ')}.`
}

export function precisionLine(p: PrecisionCounts): string {
  return `${p.point} na porta, ${p.street} no centro da rua, ${p.locality} no centro do bairro ou distrito, ${p.unknown} sem localização`
}

export function errorLine(r: AddressMetrics): string {
  const o = r.observations
  if (o.accepted_with_previous === 0 || o.error_median_m == null) {
    return 'Erro medido: ainda não há ponto aceito em endereço que já tinha localização.'
  }
  const p90 = o.error_p90_m == null ? '' : `; 9 em cada 10 até ${meters(o.error_p90_m)}`
  return `Erro medido em ${plural(o.accepted_with_previous, 'ponto', 'pontos')}: metade estava até ${meters(o.error_median_m)} da porta${p90}.`
}
