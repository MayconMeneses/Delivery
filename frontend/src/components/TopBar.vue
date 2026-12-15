<script setup lang="ts">
import { useRouter } from 'vue-router'
import { api } from '../lib/api'
import { label, roleLabel } from '../lib/labels'
import { discardAll, unsent } from '../lib/courierQueue'
import { forgetSession, me } from '../lib/session'

defineProps<{ title: string }>()
const router = useRouter()

async function logout() {
  const left = unsent().length
  if (left && !window.confirm(`${left} ${left === 1 ? 'passo registrado ainda não foi enviado' : 'passos registrados ainda não foram enviados'}. ` +
    'Se sair agora, eles serão apagados deste aparelho e a loja não vai saber deles. Sair mesmo assim?')) return
  try {
    await api.logout()
  } catch { /* sem rede: a sessão expira sozinha no servidor */ }
  await discardAll()
  forgetSession()
  await router.replace({ name: 'login' })
}
</script>

<template>
  <header class="topbar">
    <div>
      <h1>{{ title }}</h1>
      <span class="muted">{{ me ? label(roleLabel, me.role) : '' }}</span>
    </div>
    <button class="btn-link" type="button" @click="logout">Sair</button>
  </header>
</template>
