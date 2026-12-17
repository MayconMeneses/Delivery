import { describe, expect, it } from 'vitest'
import cases from '../../../backend/api/payment-validation-cases.json'
import { needsCollection, remaining, suggestedMethod, validatePayment } from './payment'

describe('validação do recebimento: mesmos casos do servidor', () => {
  it('tem os casos', () => expect(cases.cases.length).toBeGreaterThanOrEqual(10))
  for (const c of cases.cases) {
    it(c.name, () => expect(validatePayment(c.payment) === null).toBe(c.valid))
  }
})

describe('cobrança na porta', () => {
  const base = { payment_status: 'pending', payment_method: 'cash', total_cents: 4590 }
  it('pedido pendente: cobra', () => expect(needsCollection(base)).toBe(true))
  it('pago na criação ou pré-pago: não cobra', () => {
    expect(needsCollection({ ...base, payment_status: 'paid' })).toBe(false)
    expect(needsCollection({ ...base, payment_method: 'prepaid' })).toBe(false)
  })
  it('loja já registrou o total: não cobra', () => expect(needsCollection({ ...base, received_cents: 4590 })).toBe(false))
  it('loja registrou uma parte: cobra o resto', () => {
    expect(needsCollection({ ...base, received_cents: 1000 })).toBe(true)
    expect(remaining(4590, 1000)).toBe(3590)
    expect(remaining(4590, 9000)).toBe(0)
  })
  it('forma sugerida segue a combinada', () => {
    expect(suggestedMethod('card_on_delivery')).toBe('card')
    expect(suggestedMethod('pix')).toBe('pix')
    expect(suggestedMethod('cash')).toBe('cash')
  })
})
