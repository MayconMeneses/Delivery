// Fila dos passos do entregador registrados no aparelho (M4, parte 1; diretriz §18).
//
// Cada passo vira um comando com chave de idempotência própria, gravado antes de qualquer envio.
// O servidor revalida tudo (permissão, situação, versão); a fila só garante ordem e reenvio seguro.
// Regras:
//  - por entrega, envia em ordem e prevê a versão: cada passo soma 1 no servidor;
//  - um passo recusado recusa os seguintes da mesma entrega registrados antes da recusa;
//  - sem rede, para tudo e tenta depois; erro do servidor (5xx), espera e tenta depois;
//  - sessão expirada (401), guarda a fila e pede novo login; 409 e outros 4xx, recusado;
//  - só envia comandos do usuário logado;
//  - comando com mais de 12 h sem envio expira (nunca é enviado).
import { ApiError } from './api'
import type { Payment } from './payment'

export type Step = 'pickup' | 'depart' | 'complete' | 'fail'
export type State = 'pending' | 'confirmed' | 'rejected'

export interface Command {
  id: string // também é a chave de idempotência
  seq: number
  userId: string
  tenantId: string
  deliveryId: string
  step: Step
  expectedVersion: number
  reason?: string
  payment?: Payment // só na conclusão: o que o entregador recebeu
  deviceAt: string // hora do aparelho; o servidor só a registra
  createdMs: number
  expiresMs: number
  state: State
  attempts: number
  retryMs: number
  error?: string
  doneMs?: number // confirmação ou recusa
}

export interface Who { userId: string; tenantId: string }

export interface Store {
  all(): Promise<Command[]>
  put(c: Command): Promise<void>
  remove(id: string): Promise<void>
}

export const TTL_MS = 12 * 60 * 60 * 1000
const KEEP_CONFIRMED_MS = 30 * 60 * 1000

export const target: Record<Step, string> = {
  pickup: 'picked_up', depart: 'in_transit', complete: 'delivered', fail: 'failed',
}

let counter = 0

/** Monta o comando. A versão esperada vem do último passo ainda não refletido no servidor. */
export function makeCommand(existing: Command[], who: Who, deliveryId: string, step: Step,
  serverVersion: number, now: number, reason?: string, payment?: Payment): Command {
  let expected = serverVersion
  for (const c of existing) {
    if (c.deliveryId === deliveryId && c.userId === who.userId && c.state !== 'rejected') {
      expected = Math.max(expected, c.expectedVersion + 1)
    }
  }
  counter = (counter + 1) % 1000
  return {
    id: crypto.randomUUID(), seq: now * 1000 + counter, userId: who.userId, tenantId: who.tenantId,
    deliveryId, step, expectedVersion: expected, reason, payment: step === 'complete' ? payment : undefined, deviceAt: new Date(now).toISOString(),
    createdMs: now, expiresMs: now + TTL_MS, state: 'pending', attempts: 0, retryMs: 0,
  }
}

export type Outcome = 'offline' | 'later' | 'login' | 'reject'

export function classify(e: unknown): Outcome {
  if (!(e instanceof ApiError)) return 'later'
  // Servidor fora (5xx) espera cada vez mais, para não sobrecarregar a volta dele.
  if (e.status >= 500 || e.status === 429) return 'later'
  if (e.isNetwork) return 'offline'
  if (e.isUnauthenticated) return 'login'
  return 'reject'
}

function backoff(attempts: number): number {
  return Math.min(5 * 60_000, 5_000 * 2 ** Math.min(attempts, 6))
}

export interface FlushResult { sent: number; rejected: number; offline: boolean; needsLogin: boolean }

/** Envia o que estiver pendente do usuário, na ordem. Nunca lança: o resultado fica em cada comando. */
export async function flush(store: Store, who: Who, send: (c: Command) => Promise<unknown>, now: () => number): Promise<FlushResult> {
  const out: FlushResult = { sent: 0, rejected: 0, offline: false, needsLogin: false }
  const all = (await store.all()).sort((a, b) => a.seq - b.seq)
  const held = new Set<string>()
  for (const c of all) {
    if (c.userId !== who.userId) continue
    if (c.state === 'confirmed') {
      if (now() - (c.doneMs ?? 0) > KEEP_CONFIRMED_MS) await store.remove(c.id)
      continue
    }
    if (c.state === 'rejected') continue
    const before = all.find((r) => r.state === 'rejected' && r.userId === c.userId && r.deliveryId === c.deliveryId &&
      r.seq < c.seq && c.createdMs <= (r.doneMs ?? 0))
    if (before) {
      await reject(store, c, 'Não enviado: um passo anterior desta entrega foi recusado.', now(), out)
      continue
    }
    if (held.has(c.deliveryId)) continue
    if (now() > c.expiresMs) {
      await reject(store, c, 'Não enviado: ficou mais de 12 horas sem conexão.', now(), out)
      continue
    }
    if (c.retryMs > now()) {
      held.add(c.deliveryId)
      continue
    }
    try {
      await send(c)
      c.state = 'confirmed'
      c.doneMs = now()
      c.error = undefined
      await store.put(c)
      out.sent++
    } catch (e) {
      const kind = classify(e)
      if (kind === 'reject') {
        await reject(store, c, e instanceof Error ? e.message : 'Recusado pelo servidor.', now(), out)
        continue
      }
      c.attempts++
      c.error = e instanceof Error ? e.message : String(e)
      if (kind === 'later') c.retryMs = now() + backoff(c.attempts)
      await store.put(c)
      if (kind === 'offline') {
        out.offline = true
        return out
      }
      if (kind === 'login') {
        out.needsLogin = true
        return out
      }
      held.add(c.deliveryId)
    }
  }
  return out
}

async function reject(store: Store, c: Command, why: string, at: number, out: FlushResult) {
  c.state = 'rejected'
  c.error = why
  c.doneMs = at
  await store.put(c)
  out.rejected++
}

export interface Effective { status: string; version: number; waiting: Command[] }

/**
 * O que o entregador vê para uma entrega: a situação do servidor mais os passos ainda não
 * refletidos nela. `waiting` são os que o servidor ainda não confirmou.
 */
export function effective(deliveryId: string, serverStatus: string, serverVersion: number, cmds: Command[]): Effective {
  let status = serverStatus
  let version = serverVersion
  const waiting: Command[] = []
  for (const c of [...cmds].sort((a, b) => a.seq - b.seq)) {
    if (c.deliveryId !== deliveryId || c.state === 'rejected' || c.expectedVersion < serverVersion) continue
    status = target[c.step]
    version = c.expectedVersion + 1
    if (c.state === 'pending') waiting.push(c)
  }
  return { status, version, waiting }
}

/** Armazenamento em memória (testes e navegador sem IndexedDB). */
export class MemoryStore implements Store {
  private items = new Map<string, Command>()
  async all() { return [...this.items.values()].map((c) => ({ ...c })) }
  async put(c: Command) { this.items.set(c.id, { ...c }) }
  async remove(id: string) { this.items.delete(id) }
}
