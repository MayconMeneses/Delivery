<script setup lang="ts">
// Proposta de rotas: calcular não altera nada; só "Aplicar" atribui as entregas.
import { computed, ref, watch } from 'vue'
import MapView, { type MapPoint } from './MapView.vue'
import MarkerPicker from './MarkerPicker.vue'
import { api, ApiError, type ActiveRoute, type BoardItem, type Courier, type EstablishmentLocation, type RoutePlan } from '../lib/api'
import { withIntent } from '../lib/intent'
import { addressLine, shortId, timeHM } from '../lib/format'
import { changeText, formatDistance, formatMinutes, planMessage, startLabel, unallocatedReason } from '../lib/routes'
import { mapKey, POINT_ZOOM } from '../lib/mapConfig'
import { can } from '../lib/session'

const props = defineProps<{ items: BoardItem[]; couriers: Courier[] }>()
const emit = defineEmits<{ applied: [message: string] }>()

const open = ref(false)
const loaded = ref(false)
const origin = ref<EstablishmentLocation | null>(null)
const marking = ref(false)
const maxStops = ref(5)
const reason = ref('')
const plan = ref<RoutePlan | null>(null)
const busy = ref(false)
const error = ref('')
const hasMap = mapKey() !== ''

// Quem ainda não confirmou a última mudança de rota. Recarrega junto com o painel.
const active = ref<ActiveRoute[]>([])
const activeError = ref(false)
const waiting = computed(() => active.value.filter((a) => !a.acknowledged_at))
watch(() => props.items, async () => {
  try {
    active.value = await api.activeRoutes()
    activeError.value = false
  } catch {
    activeError.value = true
  }
}, { immediate: true })

async function guard(run: () => Promise<void>) {
  busy.value = true
  error.value = ''
  try {
    await run()
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Falha inesperada.'
  } finally {
    busy.value = false
  }
}

function toggle() {
  open.value = !open.value
  plan.value = null
  loaded.value = false
  if (open.value) {
    void guard(async () => {
      origin.value = (await api.establishmentLocation()).location
      loaded.value = true
    })
  }
}

const saveOrigin = (lat: number, lng: number) => guard(async () => {
  origin.value = (await api.setEstablishmentLocation({
    lat, lng, return_to_origin: origin.value?.return_to_origin ?? false, expected_version: origin.value?.version ?? 0,
  })).location
  marking.value = false
  plan.value = null
})

const calculate = () => guard(async () => {
  plan.value = null
  const why = reason.value.trim()
  plan.value = await withIntent(`route-plan:${maxStops.value}:${why}`, (k) => api.createRoutePlan(maxStops.value, why, k))
})

const apply = () => guard(async () => {
  const p = plan.value!
  try {
    await withIntent(`route-apply:${p.id}`, (k) => api.applyRoutePlan(p.id, k))
  } catch (e) {
    if (e instanceof ApiError && e.isConflict) plan.value = null
    throw e
  }
  plan.value = null
  open.value = false
  emit('applied', 'Rotas aplicadas. Cada entregador vê um aviso para confirmar a nova ordem.')
})

const message = computed(() => (plan.value ? planMessage(plan.value) : ''))
const change = (courierId: string) => plan.value?.changes.find((c) => c.courier_id === courierId)
const courierName = (id: string) => props.couriers.find((c) => c.id === id)?.name ?? 'Entregador'
const order = (deliveryId: string) => props.items.find((i) => i.delivery_id === deliveryId)
function title(deliveryId: string) {
  const i = order(deliveryId)
  return i ? `${shortId(i.id)} · ${i.customer_name}` : 'Pedido que saiu do painel'
}
function approximate(deliveryId: string) {
  const i = order(deliveryId)
  return !!i && i.address.quality !== 'confirmed_manual'
}
const points = computed<MapPoint[]>(() => {
  if (!plan.value) return []
  const out: MapPoint[] = [{ ...plan.value.origin, kind: 'current', label: 'Ponto de saída' }]
  for (const r of plan.value.routes) {
    r.stops.forEach((s, n) => {
      const a = order(s.delivery_id)?.address
      if (a?.lat != null && a.lng != null) {
        out.push({ lat: a.lat, lng: a.lng, kind: 'observed', label: `${courierName(r.courier_id)}: parada ${n + 1}` })
      }
    })
  }
  return out
})
</script>

<template>
  <section class="card stack" aria-labelledby="routes-title">
    <div class="row">
      <h2 id="routes-title" class="grow">Rotas</h2>
      <button class="btn" type="button" :aria-expanded="open" @click="toggle">{{ open ? 'Fechar' : 'Planejar rotas' }}</button>
    </div>
    <p v-for="a in waiting" :key="a.route_id" class="alert alert-warn">
      {{ courierName(a.courier_id) }} ainda não confirmou a rota de {{ timeHM(new Date(a.created_at)) }}. Se ele já saiu, avise-o.
    </p>
    <p v-if="activeError" class="muted">Não foi possível ver as confirmações das rotas agora.</p>

    <template v-if="open">
      <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>

      <template v-if="loaded && (!origin || marking)">
        <p v-if="!origin" class="alert alert-warn">
          Falta marcar de onde os entregadores saem.
          <template v-if="!can('tenant.admin')">Peça ao proprietário para marcar.</template>
        </p>
        <MarkerPicker v-if="can('tenant.admin')" :lat="origin?.lat ?? null" :lng="origin?.lng ?? null" :confirmed="!!origin"
          target="entrada do estabelecimento" @confirm="saveOrigin" @cancel="origin ? (marking = false) : (open = false)" />
      </template>

      <form v-else-if="loaded" class="row" @submit.prevent="calculate">
        <div class="field">
          <label for="max-stops">Paradas por entregador (no máximo)</label>
          <input id="max-stops" v-model.number="maxStops" type="number" min="1" max="20" required />
        </div>
        <div class="field grow">
          <label for="plan-reason">Motivo (opcional)</label>
          <input id="plan-reason" v-model="reason" type="text" maxlength="200" placeholder="replanejamento manual" />
        </div>
        <button class="btn btn-primary" :disabled="busy">{{ busy && !plan ? 'Calculando…' : 'Calcular rotas' }}</button>
        <button v-if="can('tenant.admin')" class="btn-link" type="button" @click="marking = true">Mudar ponto de saída</button>
      </form>

      <template v-if="plan">
        <p v-if="message" class="alert alert-warn" role="status">{{ message }}</p>
        <template v-else>
          <p v-if="plan.estimate_method === 'road_network'" class="muted" role="status">
            Distâncias pelas ruas do mapa. Os horários são estimados, sem contar trânsito.
          </p>
          <p v-else class="alert alert-warn" role="status">
            Distâncias e horários são <strong>estimativas em linha reta</strong>, não seguem as ruas. Confira a ordem antes de aplicar.
          </p>
          <MapView v-if="hasMap" :points="points" :view="{ ...plan.origin, zoom: POINT_ZOOM }" fit label="Mapa da saída e das paradas" />
          <div v-for="r in plan.routes" :key="r.courier_id" class="route">
            <h3>{{ courierName(r.courier_id) }}</h3>
            <p class="muted">{{ r.stops.length }} {{ r.stops.length === 1 ? 'parada' : 'paradas' }} · cerca de {{ formatDistance(r.distance_m) }} · {{ formatMinutes(r.duration_s) }}</p>
            <p v-if="change(r.courier_id)" class="muted">{{ changeText(change(r.courier_id)!) }}</p>
            <p v-if="r.start" class="muted">{{ startLabel[r.start] ?? 'Já na rua.' }} Quem leva cada entrega não muda.</p>
            <ol>
              <li v-for="id in r.frozen ?? []" :key="id">
                <strong>{{ title(id) }}</strong>
                <div v-if="order(id)">{{ addressLine(order(id)!.address) }}</div>
                <div class="muted">a caminho agora · mantida na frente</div>
              </li>
              <li v-for="s in r.stops" :key="s.delivery_id">
                <strong>{{ title(s.delivery_id) }}</strong>
                <div v-if="order(s.delivery_id)">{{ addressLine(order(s.delivery_id)!.address) }}</div>
                <div class="muted">
                  chega em cerca de {{ formatMinutes(s.arrival_s) }}
                  <span v-if="approximate(s.delivery_id)" class="warn"> · localização aproximada</span>
                </div>
              </li>
            </ol>
          </div>
        </template>

        <div v-if="plan.unallocated.length">
          <h3>Fora das rotas</h3>
          <ul>
            <li v-for="u in plan.unallocated" :key="u.delivery_id">
              <strong>{{ title(u.delivery_id) }}</strong>: {{ unallocatedReason[u.reason] ?? u.reason }}
            </li>
          </ul>
        </div>

        <div v-if="plan.routes.length && can('routes.apply')" class="row">
          <button class="btn btn-primary" type="button" :disabled="busy" @click="apply">Aplicar rotas</button>
          <button class="btn-link" type="button" :disabled="busy" @click="plan = null">Descartar</button>
        </div>
      </template>
    </template>
  </section>
</template>

<style scoped>
p, h2 { margin: 0; }
form { align-items: end; gap: .75rem; }
.route { border-top: 1px solid var(--line); padding-top: .75rem; }
h3 { font-size: 1rem; margin-bottom: .25rem; }
ol, ul { margin: .4rem 0 0; padding-left: 1.4rem; display: grid; gap: .5rem; overflow-wrap: anywhere; }
.warn { color: var(--warn); font-weight: 600; }
</style>
