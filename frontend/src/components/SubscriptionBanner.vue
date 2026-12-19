<script setup lang="ts">
// Aviso de prazo da assinatura (D-08). Só para quem vê pedidos; o entregador não vê.
import { computed, onMounted, ref } from 'vue'
import { api } from '../lib/api'
import { can } from '../lib/session'
import { subscriptionNotice, type Subscription } from '../lib/subscription'

const sub = ref<Subscription | null>(null)
const notice = computed(() => subscriptionNotice(sub.value))

onMounted(async () => {
  if (!can('orders.read')) return
  try {
    sub.value = await api.subscription()
  } catch {
    // Sem o aviso o painel continua funcionando; o servidor barra o que tiver de barrar.
  }
})
</script>

<template>
  <p v-if="notice" class="sub-notice" :class="`sub-${notice.level}`" :role="notice.level === 'info' ? 'status' : 'alert'">
    {{ notice.text }}
  </p>
</template>

<style scoped>
.sub-notice { margin: 0; padding: .6rem 1rem; font-weight: 600; border-bottom: 1px solid var(--line); }
.sub-info { background: #eef4ff; color: #1d3a75; }
.sub-warn { background: #fff4d6; color: #5c4300; }
.sub-error { background: #fde8e8; color: #7a1c1c; }
</style>
