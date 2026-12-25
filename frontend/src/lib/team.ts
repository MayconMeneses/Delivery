// Equipe e link de acesso (D-14).
import type { TeamInput } from './api'
import { MIN_PASSWORD } from './password'

/** O que cada perfil faz, em uma frase, para quem está cadastrando. */
export const roleHint: Record<string, string> = {
  manager: 'Cuida de tudo na loja, menos da assinatura e dos logins de dono, gerente e auditor.',
  dispatcher: 'Registra pedidos, escolhe entregadores e planeja rotas.',
  attendant: 'Registra pedidos e clientes.',
  courier: 'Vê só as próprias entregas, no celular.',
  auditor: 'Só consulta pedidos e financeiro; não muda nada.',
}

/** Celular como o servidor grava: só números, com 55. Vazio se não for celular com DDD. */
export function mobile(text: string): string {
  if (!/^[0-9 ()+.-]+$/.test(text.trim())) return ''
  let d = text.replace(/\D/g, '').replace(/^0+/, '')
  if (d.length === 11) d = '55' + d
  return /^55[1-9][1-9]9\d{8}$/.test(d) ? d : ''
}

/** 5588999990000 → (88) 99999-0000 */
export function showPhone(phone: string): string {
  const m = /^55(\d{2})(\d{5})(\d{4})$/.exec(phone)
  return m ? `(${m[1]}) ${m[2]}-${m[3]}` : phone
}

/** Primeiro problema do cadastro, ou '' se dá para enviar. O servidor confere de novo. */
export function memberProblem(m: TeamInput): string {
  if (!m.name.trim()) return 'Informe o nome.'
  if (!m.role) return 'Escolha o perfil.'
  if (!m.phone.trim() && !m.email.trim()) return 'Informe o celular ou o e-mail: é com ele que a pessoa entra.'
  if (m.phone.trim() && !mobile(m.phone)) return 'Celular inválido. Escreva o DDD e os 9 números.'
  if (m.email.trim() && !/^[^\s@]+@[^\s@]+$/.test(m.email.trim())) return 'E-mail inválido.'
  return ''
}

/** O código vai depois do #: o navegador não manda essa parte ao servidor nem à prévia do WhatsApp. */
export const accessLinkUrl = (origin: string, code: string) => `${origin}/acesso#${code}`

export function accessMessage(name: string, storeName: string, link: string): string {
  return `Olá, ${name.trim().split(/\s+/)[0]}! Este é o seu acesso ao sistema de entregas de ${storeName}. ` +
    `Abra e escolha a sua senha: ${link} (vale por 24 horas e só uma vez; não repasse a ninguém).`
}

/** Sem celular, o WhatsApp pergunta para quem enviar. */
export const accessWhatsappUrl = (phone: string, text: string) => `https://wa.me/${phone}?text=${encodeURIComponent(text)}`

export function newPasswordProblem(next: string, repeat: string): string {
  if ([...next].length < MIN_PASSWORD) return `A senha precisa ter pelo menos ${MIN_PASSWORD} caracteres.`
  return next === repeat ? '' : 'As duas senhas não são iguais.'
}
