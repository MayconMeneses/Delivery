<script setup lang="ts">
import { computed, ref } from 'vue'
import type { CourierTask } from '../lib/api'
import { commands, record } from '../lib/courierQueue'
import { effective, type Step } from '../lib/offlineQueue'
import { addressLine, formatCents, parseReais, shortId } from '../lib/format'
import { methodLabel, needsCollection, type Payment, type PaymentMethod, remaining, suggestedMethod, validatePayment } from '../lib/payment'
import { deliveryStatus, label, paymentMethod } from '../lib/labels'
import DoorPointButton from './DoorPointButton.vue'
import OrderContents from './OrderContents.vue'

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
const received = computed(() => props.task.received_cents ?? 0)
const toCollect = computed(() => needsCollection(props.task))
const due = computed(() => remaining(props.task.total_cents, received.value))

// Recebimento na entrega: o entregador confirma forma e valor; o app só anota (D-07).
const collecting = ref(false)
const method = ref<PaymentMethod>('cash')
const amount = ref('')
const tendered = ref('')
const asText = (cents: number) => (cents / 100).toFixed(2).replace('.', ',')
const tenderedCents = computed(() => (method.value === 'cash' && tendered.value.trim() ? parseReais(tendered.value) : undefined))
const change = computed(() => {
  const a = parseReais(amount.value)
  const t = tenderedCents.value
  return a != null && t != null && t >= a ? t - a : null
})

function startCollect() {
  error.value = ''
  method.value = suggestedMethod(props.task.payment_method)
  amount.value = asText(due.value)
  tendered.value = ''
  collecting.value = true
}

function confirmCollect() {
  const a = parseReais(amount.value)
  if (a == null) {
    error.value = 'Valor recebido inválido. Use, por exemplo, 45,90.'
    return
  }
  const t = tenderedCents.value
  if (t === null) {
    error.value = 'Valor que o cliente deu inválido. Use, por exemplo, 50,00, ou deixe em branco.'
    return
  }
  const p: Payment = { method: method.value, amount_cents: a }
  if (t !== undefined) p.tendered_cents = t
  const problem = validatePayment(p)
  if (problem) {
    error.value = problem
    return
  }
  void act('complete', `Entrega concluída. Recebido: ${formatCents(a)} (${methodLabel[p.method].toLowerCase()}).`, undefined, p)
}
// geo: abre o aplicativo de mapas do aparelho, sem escolher um provedor por nós.
const mapLink = computed(() => a.value.lat != null && a.value.lng != null
  ? `geo:${a.value.lat},${a.value.lng}?q=${a.value.lat},${a.value.lng}` : '')

// O passo é gravado no aparelho e enviado na hora, se houver rede; senão, assim que ela voltar.
async function act(s: Step, done: string, why?: string, payment?: Payment) {
  error.value = ''
  busy.value = true
  try {
    await record(server.value.id, s, server.value.version, why, payment)
    failing.value = false
    collecting.value = false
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

    <OrderContents :items="task.items" :notes="task.notes" />

    <p class="pay" :class="{ collect: toCollect }">
      <template v-if="toCollect">
        Cobrar <strong>{{ formatCents(due) }}</strong> · {{ label(paymentMethod, task.payment_method) }}
        <span v-if="received > 0" class="muted"> (a loja já registrou {{ formatCents(received) }})</span>
      </template>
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
      <button v-if="!toCollect" class="btn btn-primary btn-big" :disabled="busy" @click="step('complete', 'Entrega concluída.')">Entreguei</button>
      <button v-else-if="!collecting" class="btn btn-primary btn-big" :disabled="busy" @click="startCollect">Entreguei e recebi</button>
      <form v-else class="stack collect-form" @submit.prevent="confirmCollect">
        <fieldset class="row methods">
          <legend>Como o cliente pagou</legend>
          <button v-for="(text, m) in methodLabel" :key="m" class="chip" type="button" :aria-pressed="method === m" @click="method = m">{{ text }}</button>
        </fieldset>
        <div class="field">
          <label :for="'amount-' + d.id">Valor recebido (R$)</label>
          <input :id="'amount-' + d.id" v-model="amount" inputmode="decimal" autocomplete="off" />
        </div>
        <div v-if="method === 'cash'" class="field">
          <label :for="'tendered-' + d.id">Cliente deu (R$), para o troco, opcional</label>
          <input :id="'tendered-' + d.id" v-model="tendered" inputmode="decimal" autocomplete="off" />
          <p v-if="change !== null" class="muted" role="status">Troco: <strong>{{ formatCents(change) }}</strong></p>
        </div>
        <button class="btn btn-primary btn-big" type="submit" :disabled="busy">Confirmar entrega</button>
        <button class="btn" type="button" :disabled="busy" @click="step('complete', 'Entrega concluída sem recebimento. A loja verá o pedido como pendente.')">Entreguei sem receber</button>
        <button class="btn-link" type="button" :disabled="busy" @click="collecting = false">Voltar</button>
      </form>
      <button v-if="!failing && !collecting" class="btn btn-danger btn-big" :disabled="busy" @click="failing = true">Não consegui entregar</button>
      <div v-else-if="failing" class="stack">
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
/* Ligar e Abrir no mapa: área de toque de 44 px (o entregador usa na rua, muitas vezes com uma mão). */
.contact a { font-weight: 700; display: inline-flex; align-items: center; min-height: 44px; padding: 0 .25rem; }
.pay { margin: 0; padding: .5rem .7rem; border-radius: var(--radius); background: #eef0f3; }
.pay.collect { background: #fff4e5; color: #7c2d12; }
.badge.pending { background: #fff4e5; color: #7c2d12; }
.chip { min-height: 40px; padding: .3rem .75rem; border-radius: 999px; border: 1px solid var(--line); background: var(--surface); cursor: pointer; }
.methods { border: 0; padding: 0; margin: 0; gap: .5rem; }
.methods legend { font-weight: 600; margin-bottom: .3rem; }
.chip[aria-pressed="true"] { background: var(--brand); color: #fff; border-color: var(--brand); }
</style>
