import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { passwordError, passwordProblem } from './password'

describe('passwordProblem', () => {
  const ok = 'senha-nova-ficticia'
  it('aceita o formulário certo', () => {
    expect(passwordProblem('atual-ficticia', ok, ok)).toBe('')
  })
  it('aponta cada problema', () => {
    expect(passwordProblem('', ok, ok)).toMatch(/senha atual/)
    expect(passwordProblem('atual-ficticia', 'curta', 'curta')).toMatch(/pelo menos 10/)
    expect(passwordProblem(ok, ok, ok)).toMatch(/diferente/)
    expect(passwordProblem('atual-ficticia', ok, ok + 'x')).toMatch(/não são iguais/)
  })
  it('conta caracteres como o servidor', () => {
    expect(passwordProblem('atual-ficticia', '😀'.repeat(9), '😀'.repeat(9))).toMatch(/pelo menos 10/)
    expect(passwordProblem('atual-ficticia', '😀'.repeat(10), '😀'.repeat(10))).toBe('')
  })
})

describe('passwordError', () => {
  it('mostra a recusa do servidor sem o prefixo técnico', () => {
    expect(passwordError(new ApiError(422, 'invalid', 'dados inválidos: a senha atual não confere'))).toBe('A senha atual não confere.')
  })
  it('traduz o limite de tentativas em minutos', () => {
    expect(passwordError(new ApiError(429, 'rate_limited', 'x', 601))).toMatch(/cerca de 11 min/)
  })
  it('sem rede, não afirma que a troca falhou', () => {
    expect(passwordError(new ApiError(0, 'network', 'x'))).toMatch(/não deu para confirmar/)
  })
})
