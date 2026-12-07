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
