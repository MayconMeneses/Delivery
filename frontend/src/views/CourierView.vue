<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import TopBar from '../components/TopBar.vue'
import { useLive } from '../lib/live'
import TaskCard from '../components/TaskCard.vue'
import MyTrail from '../components/MyTrail.vue'
import { api, ApiError, type Courier, type CourierCash, type CourierPay, type CourierTask, type RouteNotice } from '../lib/api'
import { noticeText } from '../lib/routes'
import { commands, dismiss, loadTasks, needsLogin, offline, queuePersistent, saveTasks, startQueue, sync } from '../lib/courierQueue'
import { me, sessionOffline } from '../lib/session'
import { withIntent } from '../lib/intent'
import { formatCents, shortId, timeHM } from '../lib/format'
import { methodLabel } from '../lib/payment'
import { courierStatus, label } from '../lib/labels'
import { shouldTrack, startTracker, type TrackerState, type TrackingConfig } from '../lib/tracking'

const tasks = ref<CourierTask[]>([])
const courier = ref<Courier | null>(null)
const cash = ref<CourierCash | null>(null)
const earned = ref<CourierPay | null>(null)
const loading = ref(true)
const error = ref('')
const notice = ref('')
const busy = ref(false)
const updatedAt = ref<Date | null>(null)
const routeNotice = ref<RouteNotice | null>(null)
// Lista salva no aparelho, mostrada quando não há rede (com a hora em que foi salva).
const savedAt = ref<Date | null>(null)
const pendingCount = computed(() => commands.value.filter((c) => c.state === 'pending').length)
const rejected = computed(() => commands.value.filter((c) => c.state === 'rejected'))
const stepName: Record<string, string> = { pickup: 'Coleta', depart: 'Saída', complete: 'Entrega', fail: 'Insucesso' }
const orderOf = (deliveryId: string) => tasks.value.find((t) => t.delivery.id === deliveryId)?.delivery.order_id ?? deliveryId

async function load() {
  await sync() // primeiro o que ficou no aparelho, para a lista já vir com isso
  try {
    const [t, c, n, money, pay] = await Promise.all([api.tasks(), api.myCourier().catch((e) => {
      if (e instanceof ApiError && e.status === 404) return null
      throw e
    }), api.routeNotice().catch(() => ({ pending: null })), // sem o aviso, as entregas continuam visíveis
    api.myCash().catch(() => null), // idem para o caixa
    api.myPay().catch(() => null)]) // e para o ganho do dia
    tasks.value = t
    courier.value = c
    cash.value = money
    earned.value = pay?.couriers[0] ?? null
    routeNotice.value = n.pending
    error.value = ''
    updatedAt.value = new Date()
    savedAt.value = null
    sessionOffline.value = false
    if (me.value) saveTasks(me.value.user_id, t)
  } catch (e) {
    const saved = e instanceof ApiError && e.isNetwork && me.value ? loadTasks(me.value.user_id) : null
    if (saved) {
      tasks.value = saved.tasks
      savedAt.value = new Date(saved.savedMs)
      error.value = ''
    } else {
      error.value = e instanceof Error ? e.message : 'Não foi possível carregar suas entregas.'
    }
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

// Posição (D-09): só com o rastreamento ligado no servidor e entrega a caminho. A posição não
// entra na fila offline; o servidor confere a janela de novo.
const tracking = ref<TrackingConfig | null>(null)
const trackState = ref<TrackerState | null>(null)
const showTrail = ref(false)
const onTheWay = computed(() => tasks.value.some((t) => t.delivery.status === 'in_transit'))
let stopTracker: (() => void) | null = null
function stopTracking() {
  stopTracker?.()
  stopTracker = null
  trackState.value = null
}
const tracks = computed(() => shouldTrack(tracking.value, tasks.value.map((t) => t.delivery.status)))
watch(tracks, (on) => {
  if (on && !stopTracker) {
    const cfg = tracking.value!
    stopTracker = startTracker({
      everyS: cfg.send_every_seconds, everyM: cfg.send_every_meters,
      send: (f) => api.sendPosition({ lat: f.lat, lng: f.lng, accuracy_m: f.accuracy_m, device_at: new Date(f.atMs).toISOString() }),
      onState: (st) => { trackState.value = st },
    })
  } else if (!on) {
    stopTracking()
  }
})
const trackText: Record<TrackerState, string> = {
  starting: 'Ligando o GPS para enviar sua localização…',
  sending: 'Enviando sua localização à loja enquanto há entrega a caminho.',
  denied: 'A localização foi negada neste navegador. A loja não vê onde você está; libere nas configurações do navegador.',
  unsupported: 'Este aparelho ou navegador não fornece localização.',
  unavailable: 'Sem sinal de GPS agora. A loja vê a última posição recebida, com a hora.',
}

// Tempo real: recarrega a cada aviso (o load também envia a fila); sem o canal, a cada 20 s.
useLive(() => void load(), 20000)
const online = () => void load()
onMounted(async () => {
  if (me.value) await startQueue({ userId: me.value.user_id, tenantId: me.value.tenant_id })
  void load()
  api.trackingConfig().then((c) => { tracking.value = c }).catch(() => { tracking.value = null })
  window.addEventListener('online', online)
})
onBeforeUnmount(() => {
  window.removeEventListener('online', online)
  stopTracking()
})
</script>

<template>
  <TopBar title="Minhas entregas" />
  <main class="courier">
    <div v-if="courier" class="card row">
      <div class="grow">
        <div class="muted">Sua situação</div>
        <strong>{{ label(courierStatus, courier.status) }}</strong>
        <div v-if="cash && (cash.in_hand_cents !== 0 || cash.received_cents !== 0)" class="cash">
          <template v-if="cash.in_hand_cents >= 0">Dinheiro com você: <strong>{{ formatCents(cash.in_hand_cents) }}</strong></template>
          <template v-else>Você entregou <strong>{{ formatCents(-cash.in_hand_cents) }}</strong> a mais do que recebeu no sistema</template>
          <span class="muted"> (para entregar à loja; confirmado só quando o gerente registra)</span>
        </div>
        <div v-if="earned && earned.total_cents > 0" class="cash">
          Você ganhou hoje: <strong>{{ formatCents(earned.total_cents) }}</strong>
          <span class="muted">
            ({{ earned.deliveries }} {{ earned.deliveries === 1 ? 'entrega' : 'entregas' }}<template v-if="earned.daily_cents"> + diária</template><template v-if="earned.adjustments_cents"> + viagens pagas</template>; cálculo da loja, pago por ela)
          </span>
        </div>
      </div>
      <button v-if="courier.status !== 'inactive'" class="btn" :disabled="busy" @click="toggle">
        {{ courier.status === 'available' ? 'Ficar offline' : 'Ficar disponível' }}
      </button>
    </div>

    <div v-if="tracking?.enabled" class="card track" :class="{ on: onTheWay && trackState === 'sending' }">
      <div class="row">
        <span class="grow" role="status">
          <template v-if="onTheWay && trackState">
            <strong :class="{ warn: trackState === 'denied' || trackState === 'unsupported' || trackState === 'unavailable' }">{{ trackText[trackState] }}</strong>
          </template>
          <template v-else>Sua localização não está sendo enviada agora.</template>
        </span>
        <button class="btn-link" type="button" :aria-expanded="showTrail" @click="showTrail = !showTrail">
          {{ showTrail ? 'Fechar meu trajeto' : 'Ver meu trajeto' }}
        </button>
      </div>
      <p class="muted">
        A localização só é enviada da saída para uma entrega até a última conclusão, para a loja ver quem está na rua
        e planejar a rota a partir de onde você está. O cliente que recebeu o link do pedido também vê onde você está
        no mapa, sem seu nome, só enquanto a entrega dele é a única a caminho. Só funciona com esta tela aberta.
      </p>
    </div>
    <MyTrail v-if="tracking?.enabled && showTrail" />

    <p v-if="needsLogin" class="alert alert-error" role="alert">
      Sua sessão expirou. Entre de novo para enviar {{ pendingCount }} {{ pendingCount === 1 ? 'passo guardado' : 'passos guardados' }} no aparelho.
      <RouterLink to="/login">Entrar</RouterLink>
    </p>
    <p v-else-if="offline || savedAt || sessionOffline" class="alert alert-warn" role="status">
      Sem conexão.
      <template v-if="savedAt">Mostrando a lista salva às {{ timeHM(savedAt) }}.</template>
      <template v-if="pendingCount"> {{ pendingCount }} {{ pendingCount === 1 ? 'passo registrado' : 'passos registrados' }} no aparelho, aguardando envio.</template>
      Os passos que você registrar agora serão enviados quando a conexão voltar.
    </p>
    <p v-if="!queuePersistent" class="alert alert-warn">Este navegador não guarda passos sem conexão. Registre com a internet ligada.</p>
    <div v-for="c in rejected" :key="c.id" class="alert alert-error row" role="alert">
      <span class="grow">
        <strong>{{ stepName[c.step] }} do pedido {{ shortId(orderOf(c.deliveryId)) }} não foi aceito pela loja.</strong>
        {{ c.error }}
        <template v-if="c.payment">
          Você registrou ter recebido <strong>{{ formatCents(c.payment.amount_cents) }}</strong> ({{ methodLabel[c.payment.method].toLowerCase() }}):
          avise a loja para conferir esse valor.
        </template>
      </span>
      <button class="btn" type="button" @click="dismiss(c.id)">Entendi</button>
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
.cash { margin-top: .3rem; }
.track { display: grid; gap: .3rem; }
.track p { margin: 0; font-size: .9rem; }
.track.on { border-color: #7c3aed; }
.track .warn { color: var(--bad); }
.courier { max-width: 560px; margin: 0 auto; padding: 1rem; display: grid; gap: .9rem; }
.empty { display: grid; gap: .25rem; text-align: center; padding: 2rem 1rem; }
</style>
