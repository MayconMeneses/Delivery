<script setup lang="ts">
// Marcação manual da porta (§13: marcador e confirmação). Nada é gravado até a pessoa
// tocar em "Confirmar este ponto".
import { computed, ref } from 'vue'
import MapView, { type MapPoint } from './MapView.vue'
import { initialMarker } from '../lib/addressPick'
import { POINT_ZOOM, defaultView, mapKey, roundCoord, validLatLng, type MapView as View } from '../lib/mapConfig'

const props = withDefaults(defineProps<{ lat: number | null; lng: number | null; confirmed: boolean; target?: string }>(),
  { target: 'porta do cliente' })
const emit = defineEmits<{ confirm: [lat: number, lng: number]; cancel: [] }>()

const start: View = validLatLng(props.lat, props.lng)
  ? { lat: props.lat!, lng: props.lng!, zoom: POINT_ZOOM }
  : defaultView()
// Ponto aproximado (da rua ou do bairro) só posiciona o mapa: já marcado, um clique o confirmaria como porta.
const point = ref(initialMarker(props.lat, props.lng, props.confirmed))
const mapRef = ref<{ center: () => { lat: number; lng: number } | null } | null>(null)
const hasMap = mapKey() !== ''

function place(lat: number, lng: number) {
  point.value = { lat: roundCoord(lat), lng: roundCoord(lng) }
}
function useCenter() {
  const c = mapRef.value?.center()
  if (c) place(c.lat, c.lng)
}
const points = computed<MapPoint[]>(() => point.value
  ? [{ ...point.value, kind: 'picked', label: 'Ponto marcado' }]
  : [])
</script>

<template>
  <div class="stack picker">
    <p class="muted">
      Toque no mapa exatamente na {{ target }}. Sem mouse: mova o mapa com as setas e use "Marcar o centro do mapa".
    </p>
    <MapView ref="mapRef" :points="points" :view="start" editable :label="'Mapa para marcar a ' + target" @pick="place" />
    <p v-if="point" class="muted" role="status">Ponto escolhido: {{ point.lat.toFixed(6) }}, {{ point.lng.toFixed(6) }}</p>
    <div class="row actions">
      <button v-if="hasMap" class="btn" type="button" @click="useCenter">Marcar o centro do mapa</button>
      <button class="btn btn-primary" type="button" :disabled="!point" @click="point && emit('confirm', point.lat, point.lng)">
        Confirmar este ponto
      </button>
      <button class="btn-link" type="button" @click="emit('cancel')">Cancelar</button>
    </div>
  </div>
</template>

<style scoped>
.picker { padding: .6rem; border: 1px solid var(--line); border-radius: 8px; }
.picker p { margin: 0; }
.actions { gap: .4rem; flex-wrap: wrap; }
</style>
