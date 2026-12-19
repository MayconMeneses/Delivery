import { describe, expect, it } from 'vitest'
import { dayMonth, nextDay, subscriptionNotice, type Subscription } from './subscription'

const base: Subscription = { status: 'trial', paid: false, covered_until: '2027-01-10', grace_until: '2027-01-17', today: '2027-01-01', days_left: 9, price_cents: null }

describe('aviso da assinatura', () => {
  it('datas sem fuso e virada de mês e ano', () => {
    expect(dayMonth('2027-01-10')).toBe('10/01')
    expect(nextDay('2027-01-17')).toBe('2027-01-18')
    expect(nextDay('2026-12-31')).toBe('2027-01-01')
    expect(nextDay('2028-02-28')).toBe('2028-02-29')
  })
  it('teste grátis: só avisa nos últimos 7 dias', () => {
    expect(subscriptionNotice(base)).toBeNull()
    expect(subscriptionNotice({ ...base, days_left: 7 })?.text).toMatch(/até 10\/01/)
    expect(subscriptionNotice({ ...base, status: 'active', paid: true, days_left: 1 })).toBeNull()
  })
  it('carência diz o dia em que bloqueia (o dia seguinte ao fim da carência)', () => {
    const n = subscriptionNotice({ ...base, status: 'grace', paid: true, days_left: -3 })
    expect(n?.level).toBe('warn')
    expect(n?.text).toMatch(/venceu em 10\/01/)
    expect(n?.text).toMatch(/a partir de 18\/01/)
    expect(subscriptionNotice({ ...base, status: 'grace' })?.text).toMatch(/teste grátis acabou/)
  })
  it('bloqueado explica o que continua', () => {
    const n = subscriptionNotice({ ...base, status: 'blocked' })
    expect(n?.level).toBe('error')
    expect(n?.text).toMatch(/em andamento/)
  })
})
