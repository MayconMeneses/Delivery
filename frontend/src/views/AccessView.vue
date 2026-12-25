<script setup lang="ts">
// Página do link de acesso (D-14): a pessoa escolhe a própria senha. Abrir não gasta o link.
import { onMounted, ref } from 'vue'
import { api, ApiError, type AccessLinkView } from '../lib/api'
import { plainError } from '../lib/errors'
import { MIN_PASSWORD } from '../lib/password'
import { newPasswordProblem, showPhone } from '../lib/team'

const code = location.hash.slice(1)
// O código sai do endereço logo de início: não fica no histórico nem numa captura da tela.
history.replaceState(history.state, '', location.pathname)

const view = ref<AccessLinkView | null>(null)
const state = ref<'loading' | 'ready' | 'gone' | 'failed' | 'done'>('loading')
const next = ref('')
const repeat = ref('')
const shown = ref(false)
const busy = ref(false)
const error = ref('')

async function open() {
  state.value = 'loading'
  if (!code) {
    state.value = 'gone'
    return
  }
  try {
    view.value = await api.openAccessLink(code)
    state.value = 'ready'
  } catch (e) {
    state.value = e instanceof ApiError && (e.status === 404 || e.status === 422) ? 'gone' : 'failed'
    error.value = plainError(e)
  }
}

async function submit() {
  error.value = newPasswordProblem(next.value, repeat.value)
  if (error.value) return
  busy.value = true
  try {
    await api.useAccessLink(code, next.value)
    next.value = repeat.value = ''
    state.value = 'done'
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) state.value = 'gone'
    else if (e instanceof ApiError && e.isNetwork) {
      error.value = 'Sem conexão: não deu para confirmar. Tente de novo; se o link não valer mais, a senha já foi gravada: é só entrar.'
    } else error.value = plainError(e)
  } finally {
    busy.value = false
  }
}
onMounted(() => { void open() })
</script>

<template>
  <main class="access">
    <div class="card stack">
      <h1>Seu acesso</h1>
      <p v-if="state === 'loading'" class="muted" role="status">Abrindo…</p>
      <template v-else-if="state === 'gone'">
        <p role="status">Este link não vale mais. Ele pode ter vencido, já ter sido usado ou ter sido trocado por outro.</p>
        <p class="muted">Se você já escolheu a senha, é só entrar. Se não, peça outro link a quem cuida da loja.</p>
        <RouterLink class="btn" :to="{ name: 'login' }">Ir para a entrada</RouterLink>
      </template>
      <template v-else-if="state === 'failed'">
        <p class="alert alert-error" role="alert">{{ error }}</p>
        <button class="btn" type="button" @click="open">Tentar de novo</button>
      </template>
      <template v-else-if="state === 'done'">
        <p class="alert alert-ok" role="status">Senha gravada.</p>
        <p v-if="view">Entre com {{ view.logins.map(showPhone).join(' ou ') }} e a senha que você escolheu.</p>
        <RouterLink class="btn btn-primary btn-big" :to="{ name: 'login' }">Entrar</RouterLink>
      </template>
      <form v-else-if="view" class="stack" novalidate @submit.prevent="submit">
        <p>Olá, {{ view.name }}. Escolha a senha para entrar no sistema de entregas de <strong>{{ view.store_name }}</strong>.</p>
        <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>
        <input class="sr-only" type="text" autocomplete="username" :value="view.logins[0]" readonly tabindex="-1" aria-hidden="true" />
        <div class="field">
          <label for="access-new">Senha</label>
          <input id="access-new" v-model="next" :type="shown ? 'text' : 'password'" autocomplete="new-password" aria-describedby="access-hint" required />
          <span id="access-hint" class="muted">Pelo menos {{ MIN_PASSWORD }} caracteres. Só você deve saber.</span>
        </div>
        <div class="field">
          <label for="access-repeat">Repita a senha</label>
          <input id="access-repeat" v-model="repeat" :type="shown ? 'text' : 'password'" autocomplete="new-password" required />
        </div>
        <label class="show"><input v-model="shown" type="checkbox" /> Mostrar senha</label>
        <button class="btn btn-primary btn-big" type="submit" :disabled="busy">{{ busy ? 'Gravando…' : 'Gravar senha' }}</button>
      </form>
    </div>
  </main>
</template>

<style scoped>
.access { min-height: 100vh; display: grid; place-items: center; padding: 1rem; }
.access > .card { width: min(100%, 420px); padding: 1.5rem; }
.access h1 { font-size: 1.5rem; margin: 0; }
.access p { margin: 0; overflow-wrap: anywhere; }
.access .field input { min-height: 44px; }
.access a.btn { text-align: center; text-decoration: none; }
.show { display: inline-flex; align-items: center; gap: .5rem; min-height: 44px; }
.show input { width: 1.5rem; height: 1.5rem; margin: 0; }
</style>
