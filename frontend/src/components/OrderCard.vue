<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, ApiError, type BoardItem, type Courier } from '../lib/api'
import { withIntent } from '../lib/intent'
import { addressLine, formatCents, shortId } from '../lib/format'
import { courierStatus, deliveryStatus, label, orderStatus, paymentMethod } from '../lib/labels'
import { can } from '../lib/session'
import OrderContents from './OrderContents.vue'
import OrderLink from './OrderLink.vue'
import OrderPayments from './OrderPayments.vue'

const props = defineProps<{ item: BoardItem; couriers: Courier[] }>()
const emit = defineEmits<{ changed: [message?: string] }>()

const busy = ref(false)
const error = ref('')
const courierId = ref(props.item.courier_id ?? '')
const cancelling = ref(false)
const reason = ref('')
const showPayments = ref(false)

const o = computed(() => props.item)
const beforePickup = computed(() => ['pending', 'assigned'].includes(o.value.delivery_status))
const assignedName = computed(() => props.couriers.find((c) => c.id === o.value.courier_id)?.name)
const canAssign = computed(() => can('deliveries.assign') && beforePickup.value)
const canCancel = computed(() => can('orders.cancel') && beforePickup.value)
const canAdvance = computed(() => can('orders.advance') && ['received', 'preparing'].includes(o.value.status))

const deliveryBadge = computed(() => {
  const s = o.value.delivery_status
  if (s === 'pending') return 'badge-pending'
  if (s === 'failed') return 'badge-bad'
  if (s === 'in_transit' || s === 'picked_up') return 'badge-ok'
  return ''
})

async function act(intent: string, run: (key: string) => Promise<unknown>, done?: string) {
  error.value = ''
  busy.value = true
  try {
    await withIntent(intent, run)
    cancelling.value = false
    emit('changed', done)
  } catch (e) {
    if (e instanceof ApiError && e.isConflict) {
      emit('changed', `${shortId(o.value.id)}: outra pessoa alterou este pedido antes. A lista foi atualizada; confira e repita se ainda fizer sentido.`)
    } else if (e instanceof ApiError && e.isNetwork) {
      error.value = e.message + ' Ao tentar de novo, a ação não será duplicada.'
    } else {
      error.value = e instanceof Error ? e.message : 'Falha inesperada.'
    }
  } finally {
    busy.value = false
  }
}

function advance(to: 'preparing' | 'ready') {
  void act(`advance:${o.value.id}:${o.value.version}:${to}`, (k) => api.advanceOrder(o.value.id, to, o.value.version, k))
}
function assign() {
  if (!courierId.value || !o.value.delivery_id) return
  void act(`assign:${o.value.delivery_id}:${o.value.delivery_version}:${courierId.value}`,
    (k) => api.assign(o.value.delivery_id!, courierId.value, o.value.delivery_version, k))
}
function cancel() {
  if (!reason.value.trim()) {
    error.value = 'Informe o motivo do cancelamento.'
    return
  }
  void act(`cancel:${o.value.id}:${o.value.version}`, (k) => api.cancelOrder(o.value.id, reason.value.trim(), o.value.version, k),
    `${shortId(o.value.id)} cancelado.`)
}
</script>

<template>
  <article class="card order" :aria-busy="busy" :aria-label="`Pedido ${shortId(o.id)}, ${o.customer_name}`">
    <header class="row">
      <strong>{{ shortId(o.id) }}</strong>
      <span class="badge">{{ label(orderStatus, o.status) }}</span>
      <span class="badge" :class="deliveryBadge">{{ label(deliveryStatus, o.delivery_status) }}</span>
      <span class="grow" />
      <strong>{{ formatCents(o.total_cents) }}</strong>
    </header>

    <div>
      <div class="name">{{ o.customer_name }}</div>
      <div class="muted">{{ addressLine(o.address) }}</div>
      <div v-if="o.address.reference" class="muted">Ref.: {{ o.address.reference }}</div>
      <div class="muted">
        {{ label(paymentMethod, o.payment_method) }}
        <span v-if="o.address.quality !== 'confirmed_manual'" class="warn"> · localização não confirmada</span>
      </div>
      <div class="muted">
        Taxa {{ formatCents(o.delivery_fee_cents) }}<template v-if="o.suggested_fee_cents !== null && o.suggested_fee_cents !== o.delivery_fee_cents"> (a tabela sugeria {{ formatCents(o.suggested_fee_cents) }})</template>
      </div>
      <div v-if="assignedName" class="muted">Entregador: <strong>{{ assignedName }}</strong></div>
    </div>

    <OrderContents :items="o.items" :notes="o.notes" />

    <div v-if="can('finance.read')">
      <button class="btn-link" type="button" :aria-expanded="showPayments" @click="showPayments = !showPayments">
        {{ showPayments ? 'Fechar pagamentos' : 'Pagamentos' }}
      </button>
      <OrderPayments v-if="showPayments" :order-id="o.id" :total-cents="o.total_cents" />
    </div>

    <OrderLink v-if="can('orders.create')" :order-id="o.id" />

    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>

    <div v-if="canAdvance" class="row">
      <button v-if="o.status === 'received'" class="btn" :disabled="busy" @click="advance('preparing')">Iniciar preparo</button>
      <button class="btn" :disabled="busy" @click="advance('ready')">Marcar pronto</button>
    </div>

    <div v-if="canAssign" class="row">
      <label class="sr-only" :for="'courier-' + o.id">Entregador</label>
      <select :id="'courier-' + o.id" v-model="courierId" class="grow select" :disabled="busy">
        <option value="" disabled>Escolher entregador</option>
        <option v-for="c in couriers" :key="c.id" :value="c.id" :disabled="c.status !== 'available'">
          {{ c.name }} — {{ label(courierStatus, c.status) }}
        </option>
      </select>
      <button class="btn btn-primary" :disabled="busy || !courierId || courierId === o.courier_id" @click="assign">
        {{ o.courier_id ? 'Reatribuir' : 'Atribuir' }}
      </button>
    </div>

    <div v-if="canCancel">
      <button v-if="!cancelling" class="btn-link" @click="cancelling = true">Cancelar pedido</button>
      <div v-else class="row">
        <label class="sr-only" :for="'reason-' + o.id">Motivo do cancelamento</label>
        <input :id="'reason-' + o.id" v-model="reason" class="grow input" placeholder="Motivo do cancelamento" maxlength="200" />
        <button class="btn btn-danger" :disabled="busy" @click="cancel">Confirmar</button>
        <button class="btn-link" :disabled="busy" @click="cancelling = false">Voltar</button>
      </div>
    </div>
  </article>
</template>

<style scoped>
.order { display: grid; grid-template-columns: minmax(0, 1fr); gap: .6rem; }
.name { font-weight: 700; }
.warn { color: var(--warn); font-weight: 600; }
.select, .input { min-width: 0; flex: 1 1 160px; min-height: 40px; padding: .4rem .5rem; border: 1px solid var(--line); border-radius: var(--radius); background: var(--surface); }
</style>
