// Textos e contas da tela de rotas (o cálculo em si é do servidor).
import type { RouteChange, RouteNotice, RoutePlan } from './api'
import { timeHM } from './format'

export const unallocatedReason: Record<string, string> = {
  no_location: 'endereço sem ponto no mapa',
  not_ready: 'pedido ainda não está pronto',
  courier_unavailable: 'o entregador atribuído não está disponível',
  courier_on_route: 'o entregador está na rua; entra na rota quando ele voltar para coletar',
  no_courier: 'nenhum entregador disponível',
  no_capacity: 'os entregadores já estão no limite de paradas',
  no_path: 'nenhum caminho encontrado até o endereço',
  not_calculated: 'o cálculo não terminou',
}

/** De onde parte a rota de quem já está na rua: posição real recente (D-09) ou estimativa. */
export const startLabel: Record<string, string> = {
  origin: 'Já na rua. Horários contados a partir do estabelecimento (estimado).',
  in_execution: 'Já na rua. Horários contados a partir da entrega a caminho (estimado).',
  last_delivered: 'Já na rua. Horários contados a partir da última entrega concluída (estimado).',
  live: 'Já na rua. Horários contados a partir da posição enviada pelo celular há menos de 2 min.',
}

/** Resumo do que a proposta muda na rota de um entregador. Ganho só quando é comparável. */
export function changeText(c: RouteChange): string {
  if (!c.had_route) return 'Rota nova.'
  const parts: string[] = []
  if (c.added.length) parts.push(`entra${c.added.length > 1 ? 'm' : ''} ${c.added.length}`)
  if (c.removed.length) parts.push(`sai${c.removed.length > 1 ? 'em' : ''} ${c.removed.length}`)
  parts.push(c.reordered ? 'ordem alterada' : 'mesma ordem')
  let gain = 'ganho não comparável (as entregas mudaram)'
  if (c.current_cost !== null) {
    const min = Math.round((c.current_cost - c.proposed_cost) / 60)
    gain = min > 0 ? `ganho estimado: cerca de ${min} min de espera somada dos clientes` : 'sem ganho estimado'
  }
  const text = parts.join(', ')
  return `${text.charAt(0).toUpperCase()}${text.slice(1)}; ${gain}.`
}

/** Texto da faixa do entregador quando a rota é nova ou mudou. */
export function noticeText(n: RouteNotice): string {
  const at = timeHM(new Date(n.created_at))
  return n.revision > 1
    ? `Sua rota mudou às ${at}. Confira a nova ordem das entregas abaixo.`
    : `Você tem uma rota nova (${at}). Confira a ordem das entregas abaixo.`
}

/** Mensagem quando não há rota para aplicar; vazio se a proposta tem rotas. */
export function planMessage(p: RoutePlan): string {
  if (p.routes.length) return ''
  switch (p.solver_status) {
    case 'nothing_to_plan': return 'Nenhum pedido pronto para montar rota agora.'
    case 'no_courier': return 'Nenhum entregador disponível agora. Peça para alguém ficar disponível e calcule de novo.'
    case 'timeout_no_solution': return 'O cálculo não terminou a tempo. Tente de novo ou atribua as entregas à mão.'
    case 'partial': return 'Nenhuma entrega coube nas rotas. Veja o motivo de cada uma abaixo.'
    default: return 'O cálculo falhou. Atribua as entregas à mão por enquanto.'
  }
}

export function formatDistance(m: number): string {
  return m < 1000 ? `${Math.round(m)} m` : `${(m / 1000).toFixed(1).replace('.', ',')} km`
}

/** Arredonda para cima: prometer menos tempo do que o estimado é pior. */
export function formatMinutes(s: number): string {
  const min = Math.ceil(s / 60)
  return min < 60 ? `${min} min` : `${Math.floor(min / 60)} h ${String(min % 60).padStart(2, '0')} min`
}
