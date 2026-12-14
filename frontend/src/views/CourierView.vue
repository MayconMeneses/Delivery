<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import TopBar from '../components/TopBar.vue'
import TaskCard from '../components/TaskCard.vue'
import { api, ApiError, type Courier, type CourierTask, type RouteNotice } from '../lib/api'
import { noticeText } from '../lib/routes'
import { withIntent } from '../lib/intent'
import { timeHM } from '../lib/format'
import { courierStatus, label } from '../lib/labels'

const tasks = ref<CourierTask[]>([])
const courier = ref<Courier | null>(null)
const loading = ref(true)
const error = ref('')
const notice = ref('')
const busy = ref(false)
const updatedAt = ref<Date | null>(null)
const routeNotice = ref<RouteNotice | null>(null)

async function load() {
  try {
    const [t, c, n] = await Promise.all([api.tasks(), api.myCourier().catch((e) => {
      if (e instanceof ApiError && e.status === 404) return null
      throw e
    }), api.routeNotice().catch(() => ({ pending: null }))]) // sem o aviso, as entregas continuam visíveis
    tasks.value = t
    courier.value = c
    routeNotice.value = n.pending
    error.value = ''
    updatedAt.value = new Date()
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Não foi possível carregar suas entregas.'
  } finally {
    loading.value = false
  }
}

async function toggle() {
  if (!courier.value) return
  const next = courier.value.status === 'available' ? 'offline' : 'available'
  busy.value = true
  error.value = ''
  try {
    courier.value = await withIntent(`status:${courier.value.id}:${courier.value.version}:${next}`,
      (k) => api.setCourierStatus(courier.value!.id, next, k))
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Falha ao mudar a situação.'
  } finally {
    busy.value = false
  }
}

async function acknowledge() {
  const n = routeNotice.value
  if (!n) return
  busy.value = true
  error.value = ''
  try {
    await withIntent(`route-ack:${n.route_id}`, (k) => api.acknowledgeRoute(n.route_id, k))
    routeNotice.value = null
  } catch (e) {
    // 409: a rota mudou de novo; a recarga abaixo traz o aviso da nova.
    if (!(e instanceof ApiError && e.isConflict)) error.value = e instanceof Error ? e.message : 'Falha ao confirmar.'
  } finally {
    busy.value = false
  }
  void load()
}

function changed(message?: string) {
  notice.value = message ?? ''
  void load()
}

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  void load()
  timer = setInterval(() => { if (document.visibilityState === 'visible') void load() }, 20000)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <TopBar title="Minhas entregas" />
  <main class="courier">
    <div v-if="courier" class="card row">
      <div class="grow">
        <div class="muted">Sua situação</div>
        <strong>{{ label(courierStatus, courier.status) }}</strong>
      </div>
      <button v-if="courier.status !== 'inactive'" class="btn" :disabled="busy" @click="toggle">
        {{ courier.status === 'available' ? 'Ficar offline' : 'Ficar disponível' }}
      </button>
    </div>

    <div v-if="routeNotice" class="alert alert-warn row" role="alert">
      <span class="grow">{{ noticeText(routeNotice) }}</span>
      <button class="btn btn-primary" type="button" :disabled="busy" @click="acknowledge">Entendi</button>
    </div>
    <p v-if="notice" class="alert alert-ok" role="status">{{ notice }}</p>
    <p v-if="error" class="alert alert-error" role="alert">
      {{ error }} <button class="btn-link" type="button" @click="load">Tentar de novo</button>
    </p>

    <p v-if="loading" class="muted">Carregando…</p>
    <div v-else-if="!tasks.length && !error" class="card empty">
      <strong>Nenhuma entrega com você agora.</strong>
      <span class="muted">Quando a loja atribuir uma entrega, ela aparece aqui.</span>
    </div>
    <TaskCard v-for="t in tasks" :key="t.delivery.id + ':' + t.delivery.version + ':' + t.order_status" :task="t" @changed="changed" />

    <div class="row foot">
      <span v-if="updatedAt" class="muted">Atualizado às {{ timeHM(updatedAt) }}</span>
      <span class="grow" />
      <button class="btn" type="button" @click="load">Atualizar</button>
    </div>
  </main>
</template>

<style scoped>
.courier { max-width: 560px; margin: 0 auto; padding: 1rem; display: grid; gap: .9rem; }
.empty { display: grid; gap: .25rem; text-align: center; padding: 2rem 1rem; }
</style>
