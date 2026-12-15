<script setup lang="ts">
import { computed, ref } from 'vue'
import type { CourierTask } from '../lib/api'
import { commands, record } from '../lib/courierQueue'
import { effective, type Step } from '../lib/offlineQueue'
import { addressLine, formatCents, shortId } from '../lib/format'
import { deliveryStatus, label, paymentMethod } from '../lib/labels'
import DoorPointButton from './DoorPointButton.vue'

const props = defineProps<{ task: CourierTask }>()
const emit = defineEmits<{ changed: [message?: string] }>()

const busy = ref(false)
const error = ref('')
const failing = ref(false)
const reason = ref('')
const stepLabel: Record<Step, string> = { pickup: 'coleta', depart: 'saída', complete: 'entrega', fail: 'insucesso' }
const reasons = ['Cliente ausente', 'Endereço não encontrado', 'Cliente recusou', 'Acesso impedido']

const server = computed(() => props.task.delivery)
// O que já foi registrado no aparelho conta, mesmo antes de o servidor confirmar.
const eff = computed(() => effective(server.value.id, server.value.status, server.value.version, commands.value))
const d = computed(() => ({ ...server.value, status: eff.value.status }))
const waiting = computed(() => eff.value.waiting.length > 0)
const a = computed(() => props.task.address)
const toCollect = computed(() => props.task.payment_status !== 'paid' && props.task.payment_method !== 'prepaid')
// geo: abre o aplicativo de mapas do aparelho, sem escolher um provedor por nós.
const mapLink = computed(() => a.value.lat != null && a.value.lng != null
  ? `geo:${a.value.lat},${a.value.lng}?q=${a.value.lat},${a.value.lng}` : '')

// O passo é gravado no aparelho e enviado na hora, se houver rede; senão, assim que ela voltar.
async function act(s: Step, done: string, why?: string) {
  error.value = ''
  busy.value = true
  try {
    await record(server.value.id, s, server.value.version, why)
    failing.value = false
    const last = commands.value.filter((c) => c.deliveryId === server.value.id).sort((a, b) => b.seq - a.seq)[0]
    if (last?.state === 'confirmed') emit('changed', done)
    else if (last?.state === 'rejected') emit('changed')
    else emit('changed', 'Registrado no aparelho. Será enviado assim que a conexão voltar.')
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Não foi possível registrar no aparelho.'
  } finally {
    busy.value = false
  }
}

const step = (s: 'pickup' | 'depart' | 'complete', done: string) => act(s, done)

function fail() {
  if (!reason.value.trim()) {
    error.value = 'Escolha ou escreva o motivo.'
    return
  }
  void act('fail', 'Insucesso registrado. Combine com a loja o retorno do pedido.', reason.value.trim())
}
</script>

<template>
  <article class="card task" :aria-busy="busy" :aria-label="`Entrega ${shortId(d.order_id)}, ${task.customer_name}`">
    <header class="row">
      <strong v-if="task.stop_position" class="stop">Parada {{ task.stop_position }}</strong>
      <strong>{{ shortId(d.order_id) }}</strong>
      <span class="badge">{{ label(deliveryStatus, d.status) }}</span>
      <span v-if="waiting" class="badge pending" title="Registrado no aparelho; o servidor ainda não confirmou">aguardando envio</span>
    </header>
    <p v-if="waiting" class="muted" role="status">
      Registrado no aparelho, ainda não confirmado pela loja: {{ eff.waiting.map((c) => stepLabel[c.step]).join(', ') }}.
    </p>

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
      <DoorPointButton v-if="!waiting" :delivery-id="d.id" />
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
.badge.pending { background: #fff4e5; color: #7c2d12; }
.chip { min-height: 40px; padding: .3rem .75rem; border-radius: 999px; border: 1px solid var(--line); background: var(--surface); cursor: pointer; }
.chip[aria-pressed="true"] { background: var(--brand); color: #fff; border-color: var(--brand); }
</style>
