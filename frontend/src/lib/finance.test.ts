import { describe, expect, it } from 'vitest'
import { divergenceLabel, handoverProblem, reversalProblem, todayISO } from './finance'

describe('entrega de dinheiro', () => {
  it('valor igual ao esperado dispensa observação', () => {
    expect(handoverProblem(1000, 1000, '')).toBeNull()
  })
  it('valor diferente exige observação', () => {
    expect(handoverProblem(800, 1000, '')).toMatch(/observação/)
    expect(handoverProblem(800, 1000, '  ')).toMatch(/observação/)
    expect(handoverProblem(800, 1000, 'faltou R$ 2')).toBeNull()
  })
  it('valor ausente, zero ou acima do limite é recusado', () => {
    expect(handoverProblem(null, 0, 'x')).not.toBeNull()
    expect(handoverProblem(0, 0, 'x')).not.toBeNull()
    expect(handoverProblem(10_000_001, 0, 'x')).not.toBeNull()
  })
})

describe('estorno', () => {
  it('motivo é obrigatório e limitado', () => {
    expect(reversalProblem('  ')).not.toBeNull()
    expect(reversalProblem('x'.repeat(201))).not.toBeNull()
    expect(reversalProblem('cliente pagou por Pix')).toBeNull()
  })
})

describe('rótulos e data', () => {
  it('toda divergência do servidor tem rótulo', () => {
    for (const k of ['cancelled_with_receipt', 'failed_with_receipt', 'received_on_paid', 'delivered_without_receipt', 'amount_mismatch']) {
      expect(divergenceLabel[k]).toBeTruthy()
    }
  })
  it('data local no formato do servidor', () => {
    expect(todayISO(new Date(2026, 2, 9, 23, 30))).toBe('2026-03-09')
  })
})
