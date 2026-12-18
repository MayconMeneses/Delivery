import { describe, expect, it } from 'vitest'
import { divergenceLabel, handoverProblem, payRuleBody, payRuleProblem, reversalProblem, todayISO, tripPayProblem } from './finance'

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

describe('regra de pagamento do entregador', () => {
  it('aceita as três formas bem preenchidas', () => {
    expect(payRuleProblem('none', 0, 0)).toBeNull()
    expect(payRuleProblem('per_delivery', 500, 0)).toBeNull()
    expect(payRuleProblem('daily_plus_per_delivery', 300, 3000)).toBeNull()
  })
  it('recusa o que o servidor recusa', () => {
    expect(payRuleProblem('per_delivery', 0, 0)).not.toBeNull()
    expect(payRuleProblem('daily_plus_per_delivery', 300, 0)).not.toBeNull()
    expect(payRuleProblem('daily_plus_per_delivery', 0, 3000)).not.toBeNull()
    expect(payRuleProblem('per_delivery', 100_001, 0)).not.toBeNull()
    expect(payRuleProblem('per_delivery', null, 0)).not.toBeNull()
    expect(payRuleProblem('bonus', 1, 0)).not.toBeNull()
  })
  it('zera o que não se aplica à forma escolhida', () => {
    expect(payRuleBody('per_delivery', 500, 3000)).toEqual({ per: 500, daily: 0 })
    expect(payRuleBody('none', 500, 3000)).toEqual({ per: 0, daily: 0 })
    expect(payRuleBody('daily_plus_per_delivery', 300, 3000)).toEqual({ per: 300, daily: 3000 })
  })
})

describe('viagem sem sucesso', () => {
  it('exige valor e motivo', () => {
    expect(tripPayProblem(500, 'ida até a zona rural')).toBeNull()
    expect(tripPayProblem(0, 'x')).not.toBeNull()
    expect(tripPayProblem(null, 'x')).not.toBeNull()
    expect(tripPayProblem(500, ' ')).toMatch(/motivo/)
  })
})
