import { describe, expect, it, vi } from 'vitest'
import { headline, isFinal, lookupOrder, orderLinkUrl, refreshMs, whatsappNumber, whatsappUrl } from './orderLink'
import { orderStatus } from './labels'

const reply = (status: number, body: unknown = {}) =>
  vi.fn(async () => new Response(JSON.stringify(body), { status })) as unknown as typeof fetch

describe('link do cliente', () => {
  it('põe o código só depois do #', () => {
    const u = new URL(orderLinkUrl('https://painel.exemplo', 'abc_-1'))
    expect(u.pathname + u.search).toBe('/acompanhar')
    expect(u.hash).toBe('#abc_-1')
  })

  it.each([
    ['(88) 99999-0000', '5588999990000'],
    ['8833334444', '558833334444'],
    ['+55 88 99999-0000', '5588999990000'],
    ['088 99999-0000', '5588999990000'],
    ['55999990000', '5555999990000'], // DDD 55 (RS), sem o código do país
    ['99999-0000', ''],
    ['', ''],
    ['12345678901234', ''],
  ])('telefone %s vira "%s"', (phone, want) => expect(whatsappNumber(phone)).toBe(want))

  it('leva o endereço inteiro na mensagem, inclusive o # e nome de loja com símbolos', () => {
    const link = orderLinkUrl('https://painel.exemplo', 'abc')
    const u = new URL(whatsappUrl('88999990000', 'Pão & Cia #1', link))
    expect(u.origin + u.pathname).toBe('https://wa.me/5588999990000')
    expect(u.hash).toBe('')
    expect(u.searchParams.get('text')).toBe(`Olá! Acompanhe seu pedido em Pão & Cia #1: ${link}`)
  })

  it('sem telefone válido, deixa o WhatsApp perguntar o contato', () => {
    expect(whatsappUrl('', 'Loja', 'x')).toMatch(/^https:\/\/wa\.me\/\?text=/)
  })

  it('consulta sem cookie e com o código só no corpo', async () => {
    const f = reply(200, { store_name: 'Loja', status: 'ready' })
    expect(await lookupOrder('segredo', f)).toEqual({ kind: 'ok', view: { store_name: 'Loja', status: 'ready' } })
    const [url, init] = (f as unknown as { mock: { calls: [string, RequestInit][] } }).mock.calls[0]!
    expect(url).not.toContain('segredo')
    expect(JSON.stringify(init.headers)).not.toContain('segredo')
    expect(init.credentials).toBe('omit')
    expect(init.body).toBe('{"code":"segredo"}')
  })

  it('separa link que não abre de falha passageira', async () => {
    expect((await lookupOrder('x', reply(404))).kind).toBe('gone')
    expect((await lookupOrder('x', reply(429))).kind).toBe('limited')
    expect((await lookupOrder('x', reply(503))).kind).toBe('offline')
    const down = (async () => { throw new TypeError('rede') }) as unknown as typeof fetch
    expect((await lookupOrder('x', down)).kind).toBe('offline')
  })

  it('consulta mais rápido só quando pode haver mapa', () => {
    expect(refreshMs({ store_name: 'L', status: 'ready' })).toBe(45_000)
    expect(refreshMs({ store_name: 'L', status: 'out_for_delivery', position: null })).toBe(30_000)
  })

  it('tem texto para toda situação de pedido; só entregue e cancelado são fim', () => {
    expect(Object.keys(headline).sort()).toEqual(Object.keys(orderStatus).sort())
    expect(Object.keys(headline).filter(isFinal).sort()).toEqual(['cancelled', 'delivered'])
  })
})
