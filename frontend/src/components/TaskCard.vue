<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, ApiError, type CourierTask } from '../lib/api'
import { withIntent } from '../lib/intent'
import { addressLine, formatCents, shortId } from '../lib/format'
import { deliveryStatus, label, paymentMethod } from '../lib/labels'
import DoorPointButton from './DoorPointButton.vue'

const props = defineProps<{ task: CourierTask }>()
const emit = defineEmits<{ changed: [message?: string] }>()

const busy = ref(false)
const error = ref('')
const failing = ref(false)
const reason = ref('')
const reasons = ['Cliente ausente', 'Endereço não encontrado', 'Cliente recusou', 'Acesso impedido']

const d = computed(() => props.task.delivery)
const a = computed(() => props.task.address)
const toCollect = computed(() => props.task.payment_status !== 'paid' && props.task.payment_method !== 'prepaid')
// geo: abre o aplicativo de mapas do aparelho, sem escolher um provedor por nós.
const mapLink = computed(() => a.value.lat != null && a.value.lng != null
  ? `geo:${a.value.lat},${a.value.lng}?q=${a.value.lat},${a.value.lng}` : '')

async function act(intent: string, run: (k: string) => Promise<unknown>, done: string) {
  error.value = ''
  busy.value = true
  try {
    await withIntent(intent, run)
    failing.value = false
    emit('changed', done)
  } catch (e) {
    if (e instanceof ApiError && e.isConflict) emit('changed', 'Esta entrega mudou (por exemplo, foi reatribuída). A lista foi atualizada.')
    else if (e instanceof ApiError && e.status === 404) emit('changed', 'Esta entrega não está mais com você.')
    else if (e instanceof ApiError && e.isNetwork) error.value = e.message + ' Toque de novo quando a conexão voltar; não será duplicado.'
    else error.value = e instanceof Error ? e.message : 'Falha inesperada.'
  } finally {
    busy.value = false
  }
}

const step = (s: 'pickup' | 'depart' | 'complete', done: string) =>
  act(`${s}:${d.value.id}:${d.value.version}`, (k) => api.step(d.value.id, s, d.value.version, k), done)

function fail() {
  if (!reason.value.trim()) {
    error.value = 'Escolha ou escreva o motivo.'
    return
  }
  void act(`fail:${d.value.id}:${d.value.version}`, (k) => api.fail(d.value.id, reason.value.trim(), d.value.version, k),
    'Insucesso registrado. Combine com a loja o retorno do pedido.')
}
</script>

<template>
  <article class="card task" :aria-busy="busy" :aria-label="`Entrega ${shortId(d.order_id)}, ${task.customer_name}`">
    <header class="row">
      <strong v-if="task.stop_position" class="stop">Parada {{ task.stop_position }}</strong>
      <strong>{{ shortId(d.order_id) }}</strong>
      <span class="badge">{{ label(deliveryStatus, d.status) }}</span>
    </header>

    <div>
      <div class="addr">{{ addressLine(a) }}</div>
      <div v-if="a.reference" class="ref">Referência: {{ a.reference }}</div>
      <div class="row contact">
        <span>{{ task.customer_name }}</span>
        <a v-if="task.customer_phone" :href="'tel:' + task.customer_phone">Ligar</a>
        <a v-if="mapLink" :href="mapLink">Abrir no mapa</a>
        <span v-else class="muted">sem localização confirmada</span>
      </div>
    </div>

    <p class="pay" :class="{ collect: toCollect }">
      <template v-if="toCollect">Cobrar <strong>{{ formatCents(task.total_cents) }}</strong> · {{ label(paymentMethod, task.payment_method) }}</template>
      <template v-else>Já pago · {{ formatCents(task.total_cents) }}</template>
    </p>

    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>

    <template v-if="d.status === 'assigned'">
      <p v-if="task.order_status !== 'ready'" class="alert alert-warn">Aguardando a loja marcar o pedido como pronto.</p>
      <button class="btn btn-primary btn-big" :disabled="busy || task.order_status !== 'ready'" @click="step('pickup', 'Coleta registrada.')">Coletei o pedido</button>
    </template>
    <button v-else-if="d.status === 'picked_up'" class="btn btn-primary btn-big" :disabled="busy" @click="step('depart', 'Boa entrega!')">Saí para entrega</button>
    <template v-else-if="d.status === 'in_transit'">
      <DoorPointButton :delivery-id="d.id" />
      <button class="btn btn-primary btn-big" :disabled="busy" @click="step('complete', 'Entrega concluída.')">Entreguei</button>
      <button v-if="!failing" class="btn btn-danger btn-big" :disabled="busy" @click="failing = true">Não consegui entregar</button>
      <div v-else class="stack">
        <div class="row">
          <button v-for="r in reasons" :key="r" class="chip" type="button" :aria-pressed="reason === r" @click="reason = r">{{ r }}</button>
        </div>
        <div class="field">
          <label :for="'reason-' + d.id">Motivo</label>
          <input :id="'reason-' + d.id" v-model="reason" maxlength="200" />
        </div>
        <div class="row">
          <button class="btn btn-danger grow" :disabled="busy" @click="fail">Registrar insucesso</button>
          <button class="btn-link" :disabled="busy" @click="failing = false">Voltar</button>
        </div>
      </div>
    </template>
  </article>
</template>

<style scoped>
.task { display: grid; grid-template-columns: minmax(0, 1fr); gap: .7rem; }
.addr { font-size: 1.1rem; font-weight: 700; }
.ref { font-weight: 600; color: var(--ink-2); }
.contact { margin-top: .3rem; gap: 1rem; }
.contact a { font-weight: 700; }
.pay { margin: 0; padding: .5rem .7rem; border-radius: var(--radius); background: #eef0f3; }
.pay.collect { background: #fff4e5; color: #7c2d12; }
.chip { min-height: 40px; padding: .3rem .75rem; border-radius: 999px; border: 1px solid var(--line); background: var(--surface); cursor: pointer; }
.chip[aria-pressed="true"] { background: var(--brand); color: #fff; border-color: var(--brand); }
</style>
