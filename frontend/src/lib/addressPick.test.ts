import { describe, expect, it } from 'vitest'
import type { AddressSuggestion } from './api'
import { applySuggestion, canPick, confirmMarker, emptyAddressForm, formPrecision, initialMarker, keepProvenance, precisionLabel } from './addressPick'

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

describe('marcador manual da porta', () => {
  const sug = { kind: 'street', ref: 'r1', label: 'Rua A', street: 'Rua A', district: 'Centro', city: 'Croatá', state: 'CE',
    postal_code: '', lat: -4.4, lng: -40.9, precision: 'street', source: 'lai', strength: 'strong', matched_via: 'name' } as const

  it('confirmar o marcador vira porta, mantendo a origem da busca', () => {
    const f = confirmMarker(applySuggestion(emptyAddressForm(), sug, ''), -4.40011, -40.90022)
    expect(f).toMatchObject({ lat: -4.40011, lng: -40.90022, location_confirmed: true, source: 'lai', source_ref: 'r1' })
    expect(formPrecision(f, sug)).toBe('point')
  })

  it('sem marcador, a precisão é a da sugestão; sem ponto, desconhecida', () => {
    const f = applySuggestion(emptyAddressForm(), sug, '')
    expect(f.location_confirmed).toBe(false)
    expect(formPrecision(f, sug)).toBe('street')
    expect(formPrecision(emptyAddressForm(), null)).toBe('unknown')
  })

  it('mudar a rua depois de escolher descarta também a porta marcada', () => {
    const f = confirmMarker(applySuggestion(emptyAddressForm(), sug, ''), -4.4, -40.9)
    const edited = keepProvenance({ ...f, street: 'Rua B' }, sug)
    expect(edited).toMatchObject({ lat: null, lng: null, location_confirmed: false, source: 'manual' })
  })

  it('endereço digitado à mão pode receber a porta marcada', () => {
    const f = confirmMarker({ ...emptyAddressForm(), street: 'Sítio Tal', city: 'Croatá', state: 'CE' }, -4.41, -40.91)
    expect(keepProvenance(f, null)).toEqual(f)
    expect(formPrecision(f, null)).toBe('point')
  })
})

describe('initialMarker', () => {
  it('ponto aproximado da rua não abre já marcado como porta', () => {
    expect(initialMarker(-4.4, -40.9, false)).toBeNull()
    expect(initialMarker(-4.4, -40.9, true)).toEqual({ lat: -4.4, lng: -40.9 })
    expect(initialMarker(null, null, true)).toBeNull()
  })
})
