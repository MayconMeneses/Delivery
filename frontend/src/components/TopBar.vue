<script setup lang="ts">
import { useRouter } from 'vue-router'
import { api } from '../lib/api'
import { label, roleLabel } from '../lib/labels'
import { me } from '../lib/session'

defineProps<{ title: string }>()
const router = useRouter()

async function logout() {
  try {
    await api.logout()
  } finally {
    me.value = null
    await router.replace({ name: 'login' })
  }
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
