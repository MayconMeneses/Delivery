import type { AddressSuggestion } from './api'

/** Campos do formulário de novo endereço. */
export interface AddressForm {
  street: string; number: string; complement: string; district: string
  city: string; state: string; postal_code: string; reference: string
  lat: number | null; lng: number | null
  source: 'manual' | 'lai' | 'correction'
  source_ref: string
}

export function emptyAddressForm(): AddressForm {
  return {
    street: '', number: '', complement: '', district: '', city: '', state: '', postal_code: '', reference: '',
    lat: null, lng: null, source: 'manual', source_ref: '',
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
  return { ...form, lat: null, lng: null, source: 'manual', source_ref: '' }
}

const precisionText: Record<string, string> = {
  point: 'ponto marcado pelo estabelecimento',
  street: 'algum ponto da rua (não a porta)',
  locality: 'região aproximada do bairro/localidade',
  unknown: 'sem localização',
}
export function precisionLabel(p: string): string {
  return precisionText[p] ?? 'sem localização'
}
