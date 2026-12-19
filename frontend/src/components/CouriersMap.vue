<script setup lang="ts">
// Quem está na rua agora (D-09): só entregadores com entrega a caminho e a última posição
// enviada pelo celular. Posição velha aparece esmaecida e com a idade: sem atualização não
// quer dizer que ele está parado ali (§18).
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import MapView, { type MapPoint } from './MapView.vue'
import { api, ApiError } from '../lib/api'
import { ageText, type LiveCourier } from '../lib/tracking'
import { defaultView } from '../lib/mapConfig'
import { timeHM } from '../lib/format'

const list = ref<LiveCourier[]>([])
const enabled = ref(true)
const error = ref('')
const loadedAt = ref<Date | null>(null)

async function load() {
  try {
    list.value = await api.liveCouriers()
    error.value = ''
    loadedAt.value = new Date()
  } catch (e) {
    // 404: rastreamento desligado neste servidor (padrão até a análise com advogado).
    if (e instanceof ApiError && e.status === 404) enabled.value = false
    else error.value = e instanceof Error ? e.message : 'Não foi possível carregar as posições.'
  }
}

const located = computed(() => list.value.filter((c) => c.lat !== null && c.lng !== null))
const points = computed<MapPoint[]>(() => located.value.map((c) => ({
  lat: c.lat!, lng: c.lng!, kind: c.fresh ? 'courier' : 'stale', accuracyM: c.accuracy_m ?? undefined,
  label: `${c.name}: ${ageText(c.age_seconds)}${c.fresh ? '' : ' (sem atualização)'}`,
})))
const view = computed(() => {
  const first = located.value[0]
  return first ? { lat: first.lat!, lng: first.lng!, zoom: 15 } : defaultView()
})
// Recria o mapa quando muda quem aparece (o enquadramento é feito ao abrir).
const mapKey = computed(() => located.value.map((c) => c.courier_id).join(','))

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  void load()
  timer = setInterval(() => { if (enabled.value) void load() }, 30_000)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <section v-if="enabled" class="card live" aria-labelledby="live-title">
    <div class="row">
      <h2 id="live-title" class="grow">Entregadores na rua</h2>
      <span v-if="loadedAt" class="muted">Atualizado às {{ timeHM(loadedAt) }}</span>
      <button class="btn" type="button" @click="load">Atualizar</button>
    </div>
    <p class="muted note">
      Posição enviada pelo celular só enquanto há entrega a caminho. Esmaecida: sem atualização há mais de 2 min;
      o entregador pode não estar mais ali (celular com a tela bloqueada ou sem sinal).
    </p>
    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>
    <p v-if="!list.length && !error" class="muted">Ninguém com entrega a caminho agora.</p>
    <ul v-else class="who">
      <li v-for="c in list" :key="c.courier_id" :class="{ stale: !c.fresh }">
        <strong>{{ c.name }}</strong>
        <span class="muted"> · {{ c.in_transit }} {{ c.in_transit === 1 ? 'entrega a caminho' : 'entregas a caminho' }} · </span>
        <span v-if="c.received_at === null">sem posição ainda</span>
        <span v-else-if="c.fresh">posição {{ ageText(c.age_seconds) }}</span>
        <span v-else>sem atualização desde {{ timeHM(new Date(c.received_at)) }} ({{ ageText(c.age_seconds) }})</span>
      </li>
    </ul>
    <MapView v-if="points.length" :key="mapKey" :points="points" :view="view" fit label="Mapa dos entregadores na rua" />
  </section>
</template>

<style scoped>
.live { display: grid; gap: .5rem; }
.live h2 { margin: 0; font-size: 1.05rem; }
.note { margin: 0; font-size: .9rem; }
.who { margin: 0; padding-left: 1.1rem; display: grid; gap: .2rem; }
.stale { opacity: .65; }
</style>
