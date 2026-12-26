import { describe, expect, it } from 'vitest'
import { dateTimeIn, pageCount, periodProblem, statusBadge } from './history'

describe('histórico de pedidos', () => {
  it('confere o período como o servidor', () => {
    expect(periodProblem('2026-01-01', '2026-01-01')).toBeNull()
    expect(periodProblem('2026-01-01', '2027-01-01')).toBeNull()
    expect(periodProblem('2026-01-01', '2027-01-02')).toMatch(/um ano/)
    expect(periodProblem('2026-01-02', '2026-01-01')).toMatch(/antes/)
    expect(periodProblem('', '2026-01-01')).toMatch(/duas datas/)
  })
  it('conta as páginas, com pelo menos uma', () => {
    expect([0, 1, 25, 26, 51].map((n) => pageCount(n, 25))).toEqual([1, 1, 1, 2, 3])
  })
  it('mostra a hora no fuso da loja', () => {
    expect(dateTimeIn('2026-03-11T02:30:00Z', 'America/Fortaleza')).toBe('10/03/2026, 23:30')
    expect(dateTimeIn('2026-03-11T02:30:00Z', 'America/Manaus')).toBe('10/03/2026, 22:30')
  })
  it('destaca o que terminou bem, mal ou segue aberto', () => {
    expect(['delivered', 'cancelled', 'delivery_failed', 'ready'].map(statusBadge)).toEqual(['badge-ok', 'badge-bad', 'badge-bad', 'badge-pending'])
  })
})
