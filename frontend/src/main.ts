import { createApp } from 'vue'
import App from './App.vue'
import { router } from './router'
import { setUnauthenticatedHandler } from './lib/api'
import { me } from './lib/session'
import './styles.css'

// Sessão expirada ou revogada em qualquer chamada: volta ao login.
setUnauthenticatedHandler(() => {
  me.value = null
  if (router.currentRoute.value.name !== 'login') void router.replace({ name: 'login', query: { expirou: '1' } })
})

createApp(App).use(router).mount('#app')

// App instalável e que abre sem rede (só no build; em desenvolvimento atrapalharia o recarregamento).
if (import.meta.env.PROD && 'serviceWorker' in navigator) {
  window.addEventListener('load', () => { void navigator.serviceWorker.register('/sw.js') })
}
