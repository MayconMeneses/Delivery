import type { AddressSuggestion } from './api'

/** Campos do formulário de novo endereço. */
export interface AddressForm {
  street: string; number: string; complement: string; district: string
  city: string; state: string; postal_code: string; reference: string
  lat: number | null; lng: number | null
  /** true só quando a pessoa marcou a porta no mapa e confirmou. */
  location_confirmed: boolean
  source: 'manual' | 'lai' | 'correction'
  source_ref: string
}

export function emptyAddressForm(): AddressForm {
  return {
    street: '', number: '', complement: '', district: '', city: '', state: '', postal_code: '', reference: '',
    lat: null, lng: null, location_confirmed: false, source: 'manual', source_ref: '',
  }
}

/** Uma sugestão só pode virar endereço se vier da base local ou de correção (provedor depende da D-03). */
export function canPick(s: AddressSuggestion): boolean {
  return s.source === 'lai' || s.source === 'correction'
}

/**
 * Aplica a sugestão ESCOLHIDA pela pessoa. Número, complemento e referência continuam
 * sendo digitados; o número só é sugerido se a pessoa já o digitou na busca.
 */
export function applySuggestion(form: AddressForm, s: AddressSuggestion, numberHint: string): AddressForm {
  if (!canPick(s)) throw new Error('sugestão de provedor não pode ser usada ainda')
  return {
    ...form,
    street: s.street || form.street,
    district: s.district,
    city: s.city,
    state: s.state,
    postal_code: s.postal_code,
    number: form.number || numberHint,
    lat: s.lat,
    lng: s.lng,
    location_confirmed: false,
    source: s.source as 'lai' | 'correction',
    source_ref: s.ref,
  }
}

/**
 * Se a pessoa mudar rua, bairro, cidade ou UF depois de escolher, a origem deixa de
 * valer: volta a ser manual e o ponto sugerido é descartado (não fica coordenada de outro lugar).
 */
export function keepProvenance(form: AddressForm, picked: AddressSuggestion | null): AddressForm {
  if (!picked || form.source === 'manual') return form
  const same = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase()
  const streetOk = picked.street === '' || same(form.street, picked.street)
  if (streetOk && same(form.district, picked.district) && same(form.city, picked.city) && same(form.state, picked.state)) {
    return form
  }
  return { ...form, lat: null, lng: null, location_confirmed: false, source: 'manual', source_ref: '' }
}

/** A pessoa marcou a porta no mapa: o ponto passa a valer como porta (precisão point no servidor). */
export function confirmMarker(form: AddressForm, lat: number, lng: number): AddressForm {
  return { ...form, lat, lng, location_confirmed: true }
}

/** Marcador já posto ao abrir o mapa: só se a pessoa confirmou a porta antes. */
export function initialMarker(lat: number | null, lng: number | null, confirmed: boolean): { lat: number; lng: number } | null {
  return confirmed && lat != null && lng != null ? { lat, lng } : null
}

/** Precisão que o servidor vai calcular, para mostrar antes de salvar. */
export function formPrecision(form: AddressForm, picked: AddressSuggestion | null): string {
  if (form.lat == null) return 'unknown'
  if (form.location_confirmed) return 'point'
  return picked?.precision ?? 'unknown'
}

const precisionText: Record<string, string> = {
  point: 'ponto da porta, conferido pela loja',
  street: 'algum ponto da rua (não a porta)',
  locality: 'região aproximada do bairro/localidade',
  unknown: 'sem localização',
}
export function precisionLabel(p: string): string {
  return precisionText[p] ?? 'sem localização'
}
