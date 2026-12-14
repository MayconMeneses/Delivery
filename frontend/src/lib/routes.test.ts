import { describe, expect, it } from 'vitest'
import type { RoutePlan } from './api'
import { formatDistance, formatMinutes, planMessage, startLabel } from './routes'

const plan = (solver_status: string, routes: RoutePlan['routes'] = []) => ({ solver_status, routes }) as RoutePlan

describe('rotas', () => {
  it('toda partida de quem está na rua tem texto e diz que é estimada', () => {
    for (const k of ['origin', 'in_execution', 'last_delivered'] satisfies NonNullable<RoutePlan['routes'][number]['start']>[]) {
      expect(startLabel[k]).toMatch(/estimado/)
    }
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
