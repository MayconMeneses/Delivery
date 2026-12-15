// Fonte do service worker do app (M4, parte 1). O vite.config.ts chama swSource no build com a
// lista exata de arquivos daquele build e grava o resultado em dist/sw.js.
//
// Guarda só o próprio app (HTML, JS, CSS, ícones) para ele abrir sem rede.
// Nunca guarda nem responde chamadas à API: dados de entregas e a fila de passos ficam com o
// app (IndexedDB e armazenamento local, com validade), e o servidor é a fonte da verdade.

/** Resumo curto e estável da lista de arquivos (FNV-1a), para nomear o cache desta versão. */
export function versionOf(files: string[]): string {
  let h = 0x811c9dc5
  for (const ch of files.join('\n')) {
    h ^= ch.codePointAt(0)!
    h = Math.imul(h, 0x01000193) >>> 0
  }
  return h.toString(16).padStart(8, '0')
}

export function swSource(files: string[]): string {
  // A versão cobre a lista de arquivos e o próprio código abaixo: qualquer mudança troca o cache.
  const body = template(files)
  return body.replace('__VERSION__', versionOf([...files, body]))
}

function template(files: string[]): string {
  return `// Gerado no build (frontend/sw/serviceWorker.ts). Não editar.
const CACHE = 'delivery-app-__VERSION__'
const PRECACHE = ${JSON.stringify(files)}

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(CACHE).then((c) => c.addAll(PRECACHE)).then(() => self.skipWaiting()))
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k.startsWith('delivery-app-') && k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  )
})

self.addEventListener('fetch', (event) => {
  const req = event.request
  const url = new URL(req.url)
  if (req.method !== 'GET' || url.origin !== self.location.origin) return
  if (url.pathname.startsWith('/api/') || url.pathname === '/healthz') return // sempre pela rede
  if (req.mode === 'navigate') {
    // Página: tenta a rede (versão nova); sem rede, abre o app guardado.
    event.respondWith(fetch(req).catch(() => caches.match('/index.html', { cacheName: CACHE, ignoreVary: true })))
    return
  }
  // ignoreVary: o servidor manda Vary: Origin, e os módulos JS são pedidos com Origin; os arquivos
  // têm hash no nome, então o conteúdo guardado é o mesmo para qualquer origem.
  event.respondWith(caches.match(req, { cacheName: CACHE, ignoreVary: true }).then((hit) => hit || fetch(req)))
})
`
}
