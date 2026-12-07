import { describe, expect, it } from 'vitest'
import type { AddressMetrics } from './api'
import { errorLine, meters, plural, precisionLine, sourceLine } from './addressMetrics'

const zero = { point: 0, street: 0, locality: 0, unknown: 0 }
function report(over: Partial<AddressMetrics> = {}): AddressMetrics {
  return {
    days: 30, since: '2026-11-07T00:00:00Z',
    addresses: { total: 0, by_source: { manual: 0, lai: 0, correction: 0, provider: 0 }, by_precision: zero },
    cities: [],
    observations: {
      pending: 0, accepted: 0, rejected: 0, accepted_with_previous: 0, accepted_without_previous: 0,
      error_median_m: null, error_p90_m: null,
    },
    corrections: 0,
    ...over,
  }
}

describe('relatório de qualidade dos endereços', () => {
  it('plural e metros', () => {
    expect(plural(1, 'ponto', 'pontos')).toBe('1 ponto')
    expect(plural(0, 'ponto', 'pontos')).toBe('0 pontos')
    expect(meters(14.6)).toBe('15 m')
    expect(meters(2350)).toBe('2,4 km')
  })

  it('origem dos endereços', () => {
    expect(sourceLine(report())).toBe('Nenhum endereço novo no período.')
    const r = report({ addresses: { total: 3, by_source: { manual: 1, lai: 2, correction: 0, provider: 0 }, by_precision: zero } })
    expect(sourceLine(r)).toBe('3 endereços novos: 2 escolhidos na busca, 1 digitado à mão.')
    const c = report({ addresses: { total: 1, by_source: { manual: 0, lai: 0, correction: 1, provider: 0 }, by_precision: zero } })
    expect(sourceLine(c)).toContain('1 de correção da loja')
  })

  it('precisão', () => {
    expect(precisionLine({ point: 1, street: 2, locality: 3, unknown: 4 }))
      .toBe('1 na porta, 2 no centro da rua, 3 no centro do bairro ou distrito, 4 sem localização')
  })

  it('erro medido só aparece quando existe', () => {
    expect(errorLine(report())).toContain('ainda não há')
    const r = report()
    r.observations = { ...r.observations, accepted: 2, accepted_with_previous: 2, error_median_m: 12.2, error_p90_m: 40 }
    expect(errorLine(r)).toBe('Erro medido em 2 pontos: metade estava até 12 m da porta; 9 em cada 10 até 40 m.')
  })
})
