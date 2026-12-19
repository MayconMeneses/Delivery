<script setup lang="ts">
// Trajeto do próprio entregador (D-09; direito de acesso, LGPD art. 18).
import { computed, ref, watch } from 'vue'
import MapView, { type MapPoint } from './MapView.vue'
import { api } from '../lib/api'
import type { Trail } from '../lib/tracking'
import { timeHM } from '../lib/format'

const date = ref('')
const trail = ref<Trail | null>(null)
const error = ref('')
const loading = ref(false)

async function load() {
  loading.value = true
  try {
    trail.value = await api.myTrail(date.value || undefined)
    if (!date.value) date.value = trail.value.date
    error.value = ''
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Não foi possível carregar o trajeto.'
  } finally {
    loading.value = false
  }
}
watch(date, (d, old) => { if (old && d) void load() })
void load()

const points = computed<MapPoint[]>(() => (trail.value?.points ?? []).map((p) => ({
  lat: p.lat, lng: p.lng, kind: 'current', label: timeHM(new Date(p.received_at)),
})))
const first = computed(() => trail.value?.points[0])
const last = computed(() => trail.value?.points.at(-1))
</script>

<template>
  <section class="card trail" aria-labelledby="trail-title">
    <h2 id="trail-title">Meu trajeto</h2>
    <p class="muted">
      Posições que a loja recebeu do seu celular durante as entregas.
      Guardadas por {{ trail?.retention_days ?? 30 }} dias e depois apagadas.
    </p>
    <label class="field">
      <span>Dia</span>
      <input v-model="date" type="date" />
    </label>
    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>
    <p v-else-if="loading" class="muted">Carregando…</p>
    <template v-else-if="trail">
      <p v-if="!trail.points.length" class="muted">Nenhuma posição neste dia.</p>
      <p v-else>
        {{ trail.points.length }} {{ trail.points.length === 1 ? 'posição' : 'posições' }},
        de {{ timeHM(new Date(first!.received_at)) }} a {{ timeHM(new Date(last!.received_at)) }}.
      </p>
      <MapView v-if="points.length" :key="trail.date" :points="points" :view="{ lat: points[0]!.lat, lng: points[0]!.lng, zoom: 15 }" fit label="Mapa do meu trajeto" />
    </template>
  </section>
</template>

<style scoped>
.trail { display: grid; gap: .5rem; }
.trail h2 { margin: 0; font-size: 1.05rem; }
.trail p { margin: 0; }
.field { display: grid; gap: .2rem; max-width: 12rem; }
</style>
