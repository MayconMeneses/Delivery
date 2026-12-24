import { describe, expect, it } from 'vitest'
import caddy from '../../../deploy/prod/web/Caddyfile?raw'
import router from '../router.ts?raw'

// O proxy de produção só entrega o painel nas telas que conhece; o resto responde 404.
// Tela nova no router sem entrar no Caddyfile daria 404 ao recarregar: este teste avisa antes.
describe('telas do painel no proxy de produção', () => {
  it('são as mesmas do router, com e sem barra no fim', () => {
    const routes = [...router.matchAll(/path: '(\/[^':]*)'/g)].map((m) => m[1]!).filter((p) => p !== '/')
    expect(routes).toContain('/painel')
    const app = caddy.match(/@app path (.+)/)![1]!.trim().split(/\s+/)
    expect([...app].sort()).toEqual(['/', ...routes, ...routes.map((p) => p + '/')].sort())
  })
})
