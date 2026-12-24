// Link de acompanhamento do cliente (D-12).

/** Endereço que o cliente abre. O código vai depois do #: o navegador não manda essa parte ao servidor. */
export function orderLinkUrl(origin: string, code: string): string {
  return `${origin}/acompanhar#${code}`
}

/** Só dígitos com o 55, como o WhatsApp exige; vazio se não parecer um telefone brasileiro. */
export function whatsappNumber(phone: string): string {
  const d = phone.replace(/\D/g, '').replace(/^0+/, '')
  if (d.length === 10 || d.length === 11) return '55' + d
  if ((d.length === 12 || d.length === 13) && d.startsWith('55')) return d
  return ''
}

/** Abre a conversa com a mensagem pronta; sem telefone válido, o WhatsApp pergunta para quem enviar. */
export function whatsappUrl(phone: string, storeName: string, link: string): string {
  const text = `Olá! Acompanhe seu pedido em ${storeName}: ${link}`
  return `https://wa.me/${whatsappNumber(phone)}?text=${encodeURIComponent(text)}`
}

export interface CourierPosition { lat: number; lng: number; accuracy_m: number; age_seconds: number; fresh: boolean }
/** position ausente: não há mapa agora; null: há mapa, mas a posição não pode ser mostrada neste momento. */
export interface CustomerView { store_name: string; status: string; position?: CourierPosition | null }

export type LookupResult =
  | { kind: 'ok'; view: CustomerView }
  | { kind: 'gone' } // inválido, vencido ou cancelado: o servidor não diz qual
  | { kind: 'limited' }
  | { kind: 'offline' }

export async function lookupOrder(code: string, fetchImpl: typeof fetch = fetch): Promise<LookupResult> {
  try {
    const res = await fetchImpl('/api/v1/public/order-status', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json', 'X-CSRF-Protection': '1' },
      credentials: 'omit',
      body: JSON.stringify({ code }),
      signal: AbortSignal.timeout(15_000),
    })
    if (res.ok) return { kind: 'ok', view: (await res.json()) as CustomerView }
    if (res.status === 404 || res.status === 422) return { kind: 'gone' }
    if (res.status === 429) return { kind: 'limited' }
  } catch { /* sem rede ou servidor fora: tenta de novo na próxima consulta */ }
  return { kind: 'offline' }
}

export const steps = [
  { status: 'received', label: 'Pedido recebido' },
  { status: 'preparing', label: 'Em preparo' },
  { status: 'ready', label: 'Pronto, aguardando a saída' },
  { status: 'out_for_delivery', label: 'Saiu para entrega' },
  { status: 'delivered', label: 'Entregue' },
]

export const headline: Record<string, string> = {
  received: 'Recebemos seu pedido',
  preparing: 'Seu pedido está em preparo',
  ready: 'Seu pedido está pronto e logo sai para entrega',
  out_for_delivery: 'Seu pedido saiu para entrega',
  delivered: 'Pedido entregue',
  delivery_failed: 'A entrega não foi concluída',
  cancelled: 'Pedido cancelado',
}

/** Com o entregador na rua, consulta no ritmo em que o celular dele envia. */
export function refreshMs(v: CustomerView | null): number {
  return v?.position !== undefined ? 30_000 : 45_000
}

/** Depois disso nada muda: a página para de consultar. */
export function isFinal(status: string): boolean {
  return status === 'delivered' || status === 'cancelled'
}
