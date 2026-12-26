<script setup lang="ts">
// O que o cliente pediu e a observação do pedido, no painel e na tela do entregador.
import { computed, ref } from 'vue'
import type { OrderLine } from '../lib/api'
import { formatCents } from '../lib/format'

// items e notes faltam na lista que o aparelho do entregador guardou antes desta versão.
const props = defineProps<{ items?: OrderLine[]; notes?: string }>()

const FEW = 6
const all = ref(false)
const lines = computed(() => props.items ?? [])
// Só recolhe se esconder ao menos duas linhas: o botão ocupa o lugar de uma.
const long = computed(() => lines.value.length > FEW + 1)
const shown = computed(() => (long.value && !all.value ? lines.value.slice(0, FEW) : lines.value))
</script>

<template>
  <div v-if="lines.length || notes" class="contents">
    <ul v-if="lines.length" aria-label="Itens do pedido">
      <li v-for="(it, i) in shown" :key="i">
        <strong class="qty">{{ it.quantity }}×</strong>
        <span class="what">{{ it.description }}</span>
        <span v-if="it.unit_price_cents !== undefined" class="muted">{{ formatCents(it.quantity * it.unit_price_cents) }}</span>
      </li>
    </ul>
    <button v-if="long" class="btn-link" type="button" :aria-expanded="all" @click="all = !all">
      {{ all ? 'Mostrar menos' : `Mostrar mais ${lines.length - FEW} itens` }}
    </button>
    <p v-if="notes" class="notes"><strong>Observação:</strong> {{ notes }}</p>
  </div>
</template>

<style scoped>
.contents { display: grid; grid-template-columns: minmax(0, 1fr); gap: .4rem; }
ul { list-style: none; margin: 0; padding: 0; display: grid; gap: .2rem; }
li { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: .5rem; }
.qty { min-width: 1.8rem; }
.what, .notes { overflow-wrap: anywhere; }
.notes { margin: 0; padding: .4rem .6rem; border-radius: var(--radius); background: #fff4e5; color: #7c2d12; }
.btn-link { justify-self: start; min-height: 44px; }
</style>
