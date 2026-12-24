<script setup lang="ts">
// Mapa simples (Leaflet + imagens da Geoapify). Mostra pontos e, se `editable`, avisa
// onde a pessoa clicou. Sem chave configurada, mostra um aviso no lugar do mapa.
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { CircleMarker, Map as LeafletMap, LayerGroup } from 'leaflet'
import 'leaflet/dist/leaflet.css'
import { MAP_ATTRIBUTION, MAP_MAX_ZOOM, mapKey, tileUrl, type MapView } from '../lib/mapConfig'

export interface MapPoint {
  lat: number
  lng: number
  /** courier: entregador com posição recente; stale: posição velha (esmaecida). */
  kind: 'current' | 'observed' | 'picked' | 'courier' | 'stale'
  label: string
  /** Raio de incerteza do GPS, em metros (desenhado como círculo). */
  accuracyM?: number
}

// fit: ao abrir, enquadra todos os pontos (sem passar do zoom de `view`).
// follow: quando o ponto muda e sai da área visível, o mapa vai até ele (sem brigar com quem arrastou).
const props = defineProps<{ points: MapPoint[]; view: MapView; editable?: boolean; fit?: boolean; follow?: boolean; label: string }>()
const emit = defineEmits<{ pick: [lat: number, lng: number] }>()

const el = ref<HTMLDivElement | null>(null)
const key = mapKey()
const failed = ref('')
let map: LeafletMap | null = null
let layer: LayerGroup | null = null
let L: typeof import('leaflet') | null = null

const colors: Record<MapPoint['kind'], string> = {
  current: '#1d4ed8', observed: '#c2410c', picked: '#15803d', courier: '#7c3aed', stale: '#9ca3af',
}

function draw() {
  if (!L || !map || !layer) return
  layer.clearLayers()
  for (const p of props.points) {
    if (p.accuracyM && p.accuracyM > 0) {
      L.circle([p.lat, p.lng], { radius: p.accuracyM, color: colors[p.kind], weight: 1, fillOpacity: 0.08 }).addTo(layer)
    }
    const m: CircleMarker = L.circleMarker([p.lat, p.lng], {
      radius: 8, color: '#ffffff', weight: 2, fillColor: colors[p.kind], fillOpacity: p.kind === 'stale' ? 0.55 : 1,
    })
    m.bindTooltip(p.label).addTo(layer)
  }
}

/** Centro atual do mapa (para marcar sem clicar, pelo teclado). */
function center(): { lat: number; lng: number } | null {
  if (!map) return null
  const c = map.getCenter()
  return { lat: c.lat, lng: c.lng }
}
defineExpose({ center })

onMounted(async () => {
  if (!key || !el.value) return
  try {
    L = await import('leaflet')
    map = L.map(el.value, { zoomControl: true, keyboard: true }).setView([props.view.lat, props.view.lng], props.view.zoom)
    L.tileLayer(tileUrl(key, L.Browser.retina), { attribution: MAP_ATTRIBUTION, maxZoom: MAP_MAX_ZOOM }).addTo(map)
    layer = L.layerGroup().addTo(map)
    map.on('click', (e) => {
      if (props.editable) emit('pick', e.latlng.lat, e.latlng.lng)
    })
    draw()
    if (props.fit && props.points.length > 1) {
      map.fitBounds(L.latLngBounds(props.points.map((p) => [p.lat, p.lng])), { padding: [30, 30], maxZoom: props.view.zoom })
    }
  } catch (e) {
    failed.value = e instanceof Error ? e.message : 'falha ao abrir o mapa'
  }
})
watch(() => props.points, () => {
  draw()
  const p = props.points[0]
  if (props.follow && p && map && !map.getBounds().pad(-0.15).contains([p.lat, p.lng])) map.panTo([p.lat, p.lng])
}, { deep: true })
onBeforeUnmount(() => {
  map?.remove()
  map = null
})
</script>

<template>
  <p v-if="!key" class="muted no-map" role="note">
    Mapa não configurado neste sistema (falta a chave da Geoapify).
  </p>
  <p v-else-if="failed" class="alert alert-error" role="alert">Não foi possível abrir o mapa: {{ failed }}</p>
  <div v-else ref="el" class="map" role="application" :aria-label="label" />
</template>

<style scoped>
.map { width: 100%; height: 280px; border-radius: 8px; border: 1px solid var(--line); z-index: 0; }
.no-map { margin: 0; }
</style>
