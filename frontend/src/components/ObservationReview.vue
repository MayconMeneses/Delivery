<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { api, ApiError, type PendingObservation } from '../lib/api'
import { withIntent } from '../lib/intent'
import { addressLine, timeHM } from '../lib/format'
import MapView, { type MapPoint } from './MapView.vue'
import { POINT_ZOOM, mapKey } from '../lib/mapConfig'

const hasMap = mapKey() !== ''
const openMap = ref('')
function mapPoints(o: PendingObservation): MapPoint[] {
  const pts: MapPoint[] = [{ lat: o.lat, lng: o.lng, kind: 'observed', label: 'Ponto do entregador', accuracyM: o.accuracy_m }]
  if (o.current_lat != null && o.current_lng != null) {
    pts.push({ lat: o.current_lat, lng: o.current_lng, kind: 'current', label: 'Localização atual do endereço' })
  }
  return pts
}

const items = ref<PendingObservation[]>([])
const busyId = ref('')
const error = ref('')
const notice = ref('')
let timer: ReturnType<typeof setInterval> | undefined

async function load() {
  try {
    items.value = await api.pendingObservations()
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Falha ao carregar os pontos.'
  }
}

async function review(o: PendingObservation, decision: 'accept' | 'reject') {
  busyId.value = o.id
  error.value = ''
  notice.value = ''
  try {
    await withIntent(`review:${o.id}:${o.version}`, (k) => api.reviewObservation(o.id, decision, '', o.version, k))
    notice.value = decision === 'accept'
      ? `Localização de ${o.customer_name} atualizada (aproximada, precisão de ${Math.round(o.accuracy_m)} m).`
      : `Ponto de ${o.customer_name} recusado.`
  } catch (e) {
    if (e instanceof ApiError && (e.isConflict || e.status === 404)) notice.value = 'Este ponto já foi revisado por outra pessoa.'
    else error.value = e instanceof Error ? e.message : 'Falha inesperada.'
  } finally {
    busyId.value = ''
    await load()
  }
}

function distance(o: PendingObservation): string {
  if (o.distance_m == null) return 'o endereço ainda não tem localização'
  return o.distance_m < 1000 ? `${Math.round(o.distance_m)} m do ponto atual` : `${(o.distance_m / 1000).toFixed(1)} km do ponto atual`
}
// Sem chave de mapa, fica só o link externo para conferir.
const osm = (o: PendingObservation) => `https://www.openstreetmap.org/?mlat=${o.lat}&mlon=${o.lng}#map=18/${o.lat}/${o.lng}`

onMounted(() => {
  void load()
  timer = setInterval(load, 60000)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <section v-if="items.length || notice || error" class="card stack review" aria-labelledby="obs-title">
    <h2 id="obs-title">Localizações para revisar <span class="badge">{{ items.length }}</span></h2>
    <p class="muted">Pontos que os entregadores salvaram na porta do cliente. Aceitar troca a localização do endereço (pedidos antigos não mudam).</p>
    <p v-if="notice" class="alert alert-ok" role="status">{{ notice }}</p>
    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>
    <ul class="list">
      <li v-for="o in items" :key="o.id" class="item">
        <div class="grow">
          <strong>{{ o.customer_name }}</strong> · {{ addressLine(o) }}
          <div class="muted">
            Salvo às {{ timeHM(new Date(o.observed_at)) }} · precisão de {{ Math.round(o.accuracy_m) }} m · {{ distance(o) }}
            <span v-if="o.accuracy_m > 50" class="warn"> · GPS fraco</span>
          </div>
          <button v-if="hasMap" class="btn-link" type="button" :aria-expanded="openMap === o.id" @click="openMap = openMap === o.id ? '' : o.id">
            {{ openMap === o.id ? 'Esconder o mapa' : 'Ver no mapa' }}
          </button>
          <a v-else :href="osm(o)" target="_blank" rel="noopener noreferrer">Ver o ponto no mapa (abre outro site)</a>
          <div v-if="openMap === o.id" class="stack map-box">
            <MapView :points="mapPoints(o)" :view="{ lat: o.lat, lng: o.lng, zoom: POINT_ZOOM }" :label="'Mapa do ponto de ' + o.customer_name" />
            <p class="muted legend"><span class="dot obs" /> ponto do entregador (círculo = precisão do GPS) <span v-if="o.current_lat != null"><span class="dot cur" /> localização atual</span></p>
          </div>
        </div>
        <div class="row actions">
          <button class="btn btn-primary" type="button" :disabled="busyId === o.id" @click="review(o, 'accept')">Aceitar</button>
          <button class="btn" type="button" :disabled="busyId === o.id" @click="review(o, 'reject')">Recusar</button>
        </div>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.review h2 { margin: 0; font-size: 1.05rem; display: flex; gap: .5rem; align-items: center; }
.list { list-style: none; margin: 0; padding: 0; display: grid; gap: .6rem; }
.item { display: flex; flex-wrap: wrap; gap: .6rem; justify-content: space-between; align-items: center;
  padding: .6rem 0; border-top: 1px solid var(--line); min-width: 0; }
.item .grow { min-width: 0; flex: 1 1 260px; overflow-wrap: anywhere; }
.actions { gap: .4rem; }
.warn { color: var(--warn); font-weight: 600; }
.map-box { margin-top: .5rem; }
.legend { margin: 0; font-size: .85rem; }
.dot { display: inline-block; width: .7rem; height: .7rem; border-radius: 50%; vertical-align: middle; margin: 0 .2rem 0 .4rem; }
.dot.obs { background: #c2410c; }
.dot.cur { background: #1d4ed8; }
</style>
