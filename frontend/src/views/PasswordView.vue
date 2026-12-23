<script setup lang="ts">
import { ref } from 'vue'
import TopBar from '../components/TopBar.vue'
import { api } from '../lib/api'
import { MIN_PASSWORD, passwordError, passwordProblem } from '../lib/password'
import { homeFor, me } from '../lib/session'

const current = ref('')
const next = ref('')
const repeat = ref('')
const show = ref(false)
const busy = ref(false)
const error = ref('')
const done = ref(false)

async function submit() {
  done.value = false
  error.value = passwordProblem(current.value, next.value, repeat.value)
  if (error.value) return
  busy.value = true
  try {
    await api.changePassword(current.value, next.value)
    done.value = true
    current.value = next.value = repeat.value = ''
    show.value = false
  } catch (e) {
    error.value = passwordError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <TopBar title="Minha senha" />
  <main class="password">
    <form class="card stack" novalidate @submit.prevent="submit">
      <h2>Trocar senha</h2>
      <p class="muted">Ao trocar, você continua conectado aqui e sai de todos os outros aparelhos.</p>
      <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>
      <p v-if="done" class="alert alert-ok" role="status">Senha trocada. Os outros aparelhos foram desconectados.</p>
      <div class="field">
        <label for="current-password">Senha atual</label>
        <input id="current-password" v-model="current" :type="show ? 'text' : 'password'" autocomplete="current-password" required />
      </div>
      <div class="field">
        <label for="new-password">Senha nova</label>
        <input id="new-password" v-model="next" :type="show ? 'text' : 'password'" autocomplete="new-password"
          aria-describedby="new-password-hint" required />
        <span id="new-password-hint" class="muted">Pelo menos {{ MIN_PASSWORD }} caracteres.</span>
      </div>
      <div class="field">
        <label for="repeat-password">Repita a senha nova</label>
        <input id="repeat-password" v-model="repeat" :type="show ? 'text' : 'password'" autocomplete="new-password" required />
      </div>
      <label class="show"><input v-model="show" type="checkbox" /> Mostrar senhas</label>
      <button class="btn btn-primary btn-big" type="submit" :disabled="busy">{{ busy ? 'Trocando…' : 'Trocar senha' }}</button>
      <RouterLink class="back" :to="homeFor(me?.role)">Voltar</RouterLink>
    </form>
  </main>
</template>

<style scoped>
.password { padding: 1rem; display: grid; justify-items: center; }
.password form { width: min(100%, 420px); }
.password form p { margin: 0; }
.password input:not([type=checkbox]) { min-height: 44px; }
.show { display: inline-flex; align-items: center; gap: .5rem; min-height: 44px; }
.show input { width: 1.5rem; height: 1.5rem; margin: 0; }
.back { display: inline-flex; align-items: center; justify-content: center; min-height: 44px; }
</style>
