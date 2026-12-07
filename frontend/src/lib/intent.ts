import { newKey } from './api'

// Uma chave de idempotência por INTENÇÃO (ação + alvo + versão vista).
// Se a rede falhar e a pessoa tentar de novo, a mesma chave é reutilizada e o
// servidor devolve a resposta original em vez de executar duas vezes.
const keys = new Map<string, string>()

export function keyFor(intent: string): string {
  let k = keys.get(intent)
  if (!k) {
    k = newKey()
    keys.set(intent, k)
  }
  return k
}

/** Chamar após sucesso ou erro definitivo (não de rede), para a próxima ação usar chave nova. */
export function settle(intent: string) {
  keys.delete(intent)
}

/** Executa a ação com a chave da intenção; só mantém a chave se a falha for de rede. */
export async function withIntent<T>(intent: string, run: (key: string) => Promise<T>): Promise<T> {
  try {
    const out = await run(keyFor(intent))
    settle(intent)
    return out
  } catch (e) {
    if (!(e instanceof Error && 'isNetwork' in e && (e as { isNetwork: boolean }).isNetwork)) settle(intent)
    throw e
  }
}
