import { describe, expect, it } from 'vitest'
import type { AddressSuggestion } from './api'
import { applySuggestion, canPick, emptyAddressForm, keepProvenance, precisionLabel } from './addressPick'

const street: AddressSuggestion = {
  kind: 'street', ref: 'street:1', label: 'Rua das Flores, Jardim, Cidade, SP',
  street: 'Rua das Flores', district: 'Jardim', city: 'Cidade', state: 'SP', postal_code: '00003-000',
  lat: -23.5, lng: -46.6, precision: 'street', source: 'lai', strength: 'strong', matched_via: '',
}

describe('applySuggestion', () => {
  it('preenche a partir da escolha e mantém lat/lng na ordem certa', () => {
    const f = applySuggestion(emptyAddressForm(), street, '250')
    expect(f).toMatchObject({ street: 'Rua das Flores', city: 'Cidade', state: 'SP', number: '250',
      lat: -23.5, lng: -46.6, source: 'lai', source_ref: 'street:1' })
  })
  it('não sobrescreve o número já digitado', () => {
    const f = applySuggestion({ ...emptyAddressForm(), number: '12' }, street, '250')
    expect(f.number).toBe('12')
  })
  it('localidade não apaga a rua digitada', () => {
    const loc: AddressSuggestion = { ...street, kind: 'locality', ref: 'locality:9', street: '', precision: 'locality' }
    const f = applySuggestion({ ...emptyAddressForm(), street: 'Estrada Velha' }, loc, '')
    expect(f.street).toBe('Estrada Velha')
    expect(f.source_ref).toBe('locality:9')
  })
  it('recusa sugestão de provedor', () => {
    const p: AddressSuggestion = { ...street, source: 'provider', kind: 'provider' }
    expect(canPick(p)).toBe(false)
    expect(() => applySuggestion(emptyAddressForm(), p, '')).toThrow()
  })
})

describe('keepProvenance', () => {
  it('mantém a origem enquanto os campos batem (sem diferenciar maiúsculas)', () => {
    const f = applySuggestion(emptyAddressForm(), street, '')
    expect(keepProvenance({ ...f, street: 'rua das flores ', complement: 'casa 2' }, street).source).toBe('lai')
  })
  it('volta para manual e descarta o ponto se a cidade mudar', () => {
    const f = applySuggestion(emptyAddressForm(), street, '')
    const g = keepProvenance({ ...f, city: 'Outra Cidade' }, street)
    expect(g).toMatchObject({ source: 'manual', source_ref: '', lat: null, lng: null })
  })
})

it('precisionLabel explica a precisão sem prometer a porta', () => {
  expect(precisionLabel('street')).toContain('não a porta')
  expect(precisionLabel('xyz')).toBe('sem localização')
})
