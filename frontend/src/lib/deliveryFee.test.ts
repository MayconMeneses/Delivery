import { describe, expect, it } from 'vitest'
import { feeHint, feeProblem, nextFee } from './deliveryFee'

describe('taxa sugerida no pedido', () => {
  it('preenche o campo vazio e troca só o que o sistema preencheu', () => {
    expect(nextFee('', '', 800)).toEqual({ fee: '8,00', auto: '8,00' })
    expect(nextFee('8,00', '8,00', 1250)).toEqual({ fee: '12,50', auto: '12,50' })
  })

  it('nunca troca o valor digitado pela pessoa', () => {
    expect(nextFee('5', '8,00', 1250)).toEqual({ fee: '5', auto: '' })
    expect(nextFee('5', '', null)).toEqual({ fee: '5', auto: '' })
  })

  it('lugar sem preço limpa a sugestão do endereço anterior, sem virar zero', () => {
    expect(nextFee('8,00', '8,00', null)).toEqual({ fee: '', auto: '' })
  })

  it('taxa zero na tabela é sugestão, não falta de preço', () => {
    expect(nextFee('', '', 0).fee).toBe('0,00')
    expect(feeHint('Centro', 0, 0)).toContain('Sugerida')
  })

  it('avisa quando não há sugestão ou o valor foi mudado', () => {
    expect(feeHint('', null, null)).toContain('sem bairro')
    expect(feeHint('Betânia', null, null)).toContain('Betânia não tem preço')
    expect(feeHint('Betânia', 800, 500)).toMatch(/A tabela sugere R\$\s8,00/)
  })
})

describe('tabela de taxas', () => {
  it('exige lugar, cidade e valor escrito', () => {
    expect(feeProblem(' ', 'Croatá', '5')).toContain('bairro')
    expect(feeProblem('Centro', 'Croatá', '')).toContain('0,00')
    expect(feeProblem('Centro', 'Croatá', '1.000,01')).toContain('1.000')
    expect(feeProblem('Centro', 'Croatá', '0,00')).toBe('')
    expect(feeProblem('Centro', 'Croatá', '1000')).toBe('')
  })
})
