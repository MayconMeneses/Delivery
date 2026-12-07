import { describe, expect, it } from 'vitest'
import { formatCents, parseReais } from './format'

describe('parseReais', () => {
  it.each([
    ['45,90', 4590], ['45.90', 4590], ['45,9', 4590], ['45', 4500], ['R$ 7', 700],
    ['1.234,50', 123450], ['1.234', 123400], ['0,01', 1], ['0', 0], [' 12,00 ', 1200],
  ])('%s -> %i centavos', (txt, cents) => {
    expect(parseReais(txt)).toBe(cents)
  })

  it.each(['', '-5', 'abc', '1,234', '12,3,4', '1e3', '12.34.5', '1,234,56', ','])('recusa %s', (txt) => {
    expect(parseReais(txt)).toBeNull()
  })

  it('não perde centavos em valores que o ponto flutuante erra', () => {
    expect(parseReais('0,29')).toBe(29)
    expect(parseReais('1,15')).toBe(115)
    expect(parseReais('19,99')).toBe(1999)
  })
})

describe('formatCents', () => {
  it('formata em reais', () => {
    expect(formatCents(5290).replace(/\s/g, ' ')).toBe('R$ 52,90')
  })
})
