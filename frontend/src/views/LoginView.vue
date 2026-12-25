<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, ApiError } from '../lib/api'
import { homeFor, loadMe } from '../lib/session'

const router = useRouter()
const route = useRoute()
const email = ref('')
const password = ref('')
const busy = ref(false)
const error = ref('')

async function submit() {
  error.value = ''
  busy.value = true
  try {
    await api.login(email.value, password.value)
    const m = await loadMe()
    await router.replace(homeFor(m?.role))
  } catch (e) {
    if (e instanceof ApiError && e.status === 429) {
      const min = Math.max(1, Math.ceil((e.retryAfter ?? 60) / 60))
      error.value = `Muitas tentativas. Aguarde cerca de ${min} min e tente de novo.`
    } else if (e instanceof ApiError && e.status === 401) {
      error.value = 'E-mail, celular ou senha incorretos.'
    } else if (e instanceof ApiError) {
      error.value = e.message
    } else {
      error.value = 'Não foi possível entrar agora.'
    }
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <main class="login">
    <form class="card stack" novalidate @submit.prevent="submit">
      <div>
        <h1>Entrar</h1>
        <p class="muted">Operação de entregas do seu estabelecimento.</p>
      </div>
      <p v-if="route.query.expirou && !error" class="alert alert-warn" role="status">
        Sua sessão terminou. Entre de novo para continuar.
      </p>
      <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>
      <div class="field">
        <label for="email">E-mail ou celular com DDD</label>
        <input id="email" v-model.trim="email" type="text" autocapitalize="none" spellcheck="false" autocomplete="username" required />
      </div>
      <div class="field">
        <label for="password">Senha</label>
        <input id="password" v-model="password" type="password" autocomplete="current-password" required />
      </div>
      <p class="muted">Esqueceu a senha? Peça um link novo a quem cuida da loja.</p>
      <button class="btn btn-primary btn-big" type="submit" :disabled="busy || !email || !password">
        {{ busy ? 'Entrando…' : 'Entrar' }}
      </button>
    </form>
  </main>
</template>

<style scoped>
.login { min-height: 100vh; display: grid; place-items: center; padding: 1rem; }
.login form { width: min(100%, 380px); padding: 1.5rem; }
.login h1 { font-size: 1.5rem; margin-bottom: .25rem; }
</style>
