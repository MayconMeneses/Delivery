/// <reference types="vitest/config" />
import { defineConfig, loadEnv, type Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import { swSource } from './sw/serviceWorker'

// Arquivos de public/ que o app precisa para abrir sem rede (os do build entram sozinhos).
const PUBLIC_SHELL = ['/', '/index.html', '/manifest.webmanifest', '/favicon.svg',
  '/icons/icon-192.png', '/icons/icon-512.png', '/icons/icon-maskable-512.png', '/icons/apple-touch-icon.png']

// Gera dist/sw.js (sw/serviceWorker.ts) com a lista exata de arquivos deste build.
function serviceWorker(): Plugin {
  let built: string[] = []
  return {
    name: 'delivery-service-worker',
    apply: 'build',
    generateBundle: {
      // Por último: o Vite ainda apaga pedaços vazios (só CSS, página sem JS), e um único arquivo
      // inexistente na lista impediria o app inteiro de ser guardado para abrir sem rede.
      order: 'post',
      handler(_, bundle) {
        built = Object.keys(bundle).filter((f) => !f.endsWith('.map') && !f.endsWith('.html'))
        this.emitFile({ type: 'asset', fileName: 'sw.js', source: swSource([...PUBLIC_SHELL, ...built.map((f) => '/' + f).sort()]) })
      },
    },
    writeBundle(_, bundle) {
      const missing = built.filter((f) => !(f in bundle))
      if (missing.length) this.error(`sw.js lista arquivos que não existem: ${missing.join(', ')}`)
    },
  }
}

// Em desenvolvimento, /api vai para o backend Go. O navegador vê uma única origem,
// então o cookie de sessão (SameSite=Strict) funciona sem CORS.
// O backend precisa de DELIVERY_ALLOWED_ORIGINS=http://localhost:5173.
// Porta 8080 ocupada? Ponha DELIVERY_API_URL=http://127.0.0.1:<porta> em .env.development.local.
export default defineConfig(({ mode }) => {
  const target = loadEnv(mode, '.', 'DELIVERY_').DELIVERY_API_URL || 'http://127.0.0.1:8080'
  return {
    plugins: [vue(), serviceWorker()],
    // acompanhar.html é a página do cliente (D-12), separada do painel; 404.html, a de endereço inexistente.
    build: { rollupOptions: { input: ['index.html', 'acompanhar.html', '404.html'] } },
    server: {
      port: 5173,
      strictPort: true,
      proxy: {
        '/api': { target, ws: true },
        '/healthz': { target },
      },
    },
    // vite preview serve o build (com o service worker) para testar a PWA e o modo sem rede.
    preview: {
      port: 4173,
      strictPort: true,
      proxy: {
        '/api': { target, ws: true },
        '/healthz': { target },
      },
    },
    test: {
      environment: 'node',
    },
  }
})
