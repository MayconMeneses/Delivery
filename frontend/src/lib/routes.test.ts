import { describe, expect, it } from 'vitest'
import type { RoutePlan } from './api'
import { changeText, formatDistance, formatMinutes, noticeText, planMessage, startLabel } from './routes'

const plan = (solver_status: string, routes: RoutePlan['routes'] = []) => ({ solver_status, routes }) as RoutePlan

describe('rotas', () => {
  it('resumo da mudança só mostra ganho quando é comparável', () => {
    const base = { courier_id: 'c', had_route: true, added: [], removed: [], reordered: true, current_cost: 1500, proposed_cost: 900 }
    expect(changeText({ ...base, had_route: false })).toBe('Rota nova.')
    expect(changeText(base)).toBe('Ordem alterada; ganho estimado: cerca de 10 min de espera somada dos clientes.')
    expect(changeText({ ...base, reordered: false, current_cost: 900 })).toBe('Mesma ordem; sem ganho estimado.')
    expect(changeText({ ...base, added: ['a', 'b'], removed: ['x'], current_cost: null }))
      .toBe('Entram 2, sai 1, ordem alterada; ganho não comparável (as entregas mudaram).')
  })

  it('aviso ao entregador diferencia rota nova de rota mudada', () => {
    const at = '2026-12-14T15:07:00-03:00'
    expect(noticeText({ route_id: 'r', revision: 1, created_at: at })).toMatch(/rota nova/)
    expect(noticeText({ route_id: 'r', revision: 2, created_at: at })).toMatch(/mudou às \d{2}:\d{2}/)
  })

  it('toda partida de quem está na rua tem texto e diz que é estimada', () => {
    for (const k of ['origin', 'in_execution', 'last_delivered'] satisfies NonNullable<RoutePlan['routes'][number]['start']>[]) {
      expect(startLabel[k]).toMatch(/estimado/)
    }
  })

  it('partida pela posição real diz de quando é, e não que é estimada', () => {
    const k: NonNullable<RoutePlan['routes'][number]['start']> = 'live'
    expect(startLabel[k]).toMatch(/celular há menos de 2 min/)
    expect(startLabel[k]).not.toMatch(/estimado/)
  })

  it('distância em metros e quilômetros', () => {
    expect(formatDistance(0)).toBe('0 m')
    expect(formatDistance(999)).toBe('999 m')
    expect(formatDistance(1540)).toBe('1,5 km')
  })
  it('minutos arredondados para cima', () => {
    expect(formatMinutes(0)).toBe('0 min')
    expect(formatMinutes(61)).toBe('2 min')
    expect(formatMinutes(3600)).toBe('1 h 00 min')
    expect(formatMinutes(3601)).toBe('1 h 01 min')
  })
  it('explica por que não há rota, sem confundir prazo com impossível', () => {
    expect(planMessage(plan('nothing_to_plan'))).toContain('Nenhum pedido pronto')
    expect(planMessage(plan('timeout_no_solution'))).toContain('não terminou a tempo')
    expect(planMessage(plan('engine_failed'))).toContain('falhou')
    expect(planMessage(plan('feasible', [{ courier_id: 'c', stops: [], distance_m: 0, duration_s: 0 }]))).toBe('')
  })
})
