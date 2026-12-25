import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { plainError } from './errors'
import { accessLinkUrl, accessMessage, accessWhatsappUrl, memberProblem, mobile, newPasswordProblem, showPhone } from './team'

describe('celular de login', () => {
  it('aceita qualquer jeito de escrever o mesmo número (igual ao servidor)', () => {
    for (const s of ['88999990000', '(88) 99999-0000', '+55 88 99999-0000', '5588999990000', '088 99999 0000']) {
      expect(mobile(s)).toBe('5588999990000')
    }
    expect(mobile('55 99999-0000')).toBe('5555999990000') // DDD 55
    for (const s of ['', '8833334444', '999990000', '10999990000', '88999990000 ramal 2']) expect(mobile(s)).toBe('')
  })
  it('mostra com máscara', () => expect(showPhone('5588999990000')).toBe('(88) 99999-0000'))
})

describe('cadastro', () => {
  const ok = { name: 'Ana', role: 'courier', email: '', phone: '88999990000' }
  it('pede um jeito de entrar', () => {
    expect(memberProblem(ok)).toBe('')
    expect(memberProblem({ ...ok, phone: '', email: 'ana@loja.com' })).toBe('')
    expect(memberProblem({ ...ok, phone: '' })).toContain('celular ou o e-mail')
    expect(memberProblem({ ...ok, phone: '3333-4444' })).toContain('Celular inválido')
    expect(memberProblem({ ...ok, email: 'ana' })).toContain('E-mail')
    expect(memberProblem({ ...ok, name: ' ' })).toContain('nome')
  })
})

describe('link de acesso', () => {
  it('leva o código depois do # e a mensagem inteira', () => {
    const url = accessLinkUrl('https://x.test', 'abc_-1')
    expect(url).toBe('https://x.test/acesso#abc_-1')
    const text = accessMessage('Ana Maria', 'Loja & Cia', url)
    expect(text).toContain('Olá, Ana!')
    expect(new URL(accessWhatsappUrl('5588999990000', text)).searchParams.get('text')).toBe(text)
  })
  it('confere a senha escolhida', () => {
    expect(newPasswordProblem('curta', 'curta')).toContain('10')
    expect(newPasswordProblem('senha-comprida', 'senha-diferente')).toContain('iguais')
    expect(newPasswordProblem('senha-comprida', 'senha-comprida')).toBe('')
  })
})

it('erro sem jargão', () => {
  expect(plainError(new ApiError(409, 'conflict', 'conflito de estado ou versão: Ana já está ativa'))).toBe('Ana já está ativa.')
  expect(plainError(new ApiError(429, 'x', 'limite', 90))).toContain('2 min')
})
