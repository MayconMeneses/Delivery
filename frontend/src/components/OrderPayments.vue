<script setup lang="ts">
// Pagamentos de um pedido: lançamentos, recebimento pela loja e estorno com motivo.
import { onMounted, ref } from 'vue'
import { api, ApiError, type PaymentEntry } from '../lib/api'
import { withIntent } from '../lib/intent'
import { formatCents, parseReais, timeHM } from '../lib/format'
import { methodLabel, remaining, validatePayment, type PaymentMethod } from '../lib/payment'
import { reversalProblem } from '../lib/finance'
import { dateTimeIn } from '../lib/history'
import { can } from '../lib/session'

const props = defineProps<{ orderId: string; totalCents: number; /** Fuso da loja: mostra também o dia (pedidos antigos). */ timezone?: string }>()
const emit = defineEmits<{ changed: [] }>()

const entries = ref<PaymentEntry[]>([])
const received = ref(0)
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const adding = ref(false)
const method = ref<PaymentMethod>('pix')
const amount = ref('')
const reversing = ref<string | null>(null)
const reason = ref('')
const manage = can('finance.manage')

async function load() {
  try {
    const r = await api.orderPayments(props.orderId)
    entries.value = r.entries
    received.value = r.received_cents
    error.value = ''
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Não foi possível carregar os pagamentos.'
  } finally {
    loading.value = false
  }
}

function openAdd() {
  adding.value = true
  notice.value = ''
  amount.value = (remaining(props.totalCents, received.value) / 100).toFixed(2).replace('.', ',')
}

async function run(intent: string, call: (key: string) => Promise<unknown>, done: string) {
  busy.value = true
  error.value = ''
  try {
    await withIntent(intent, call)
    notice.value = done
    adding.value = false
    reversing.value = null
    reason.value = ''
    await load()
    emit('changed')
  } catch (e) {
    error.value = e instanceof ApiError && e.isNetwork ? e.message + ' Ao tentar de novo, nada será duplicado.'
      : e instanceof Error ? e.message : 'Falha inesperada.'
  } finally {
    busy.value = false
  }
}

function record() {
  const cents = parseReais(amount.value)
  const p = { method: method.value, amount_cents: cents ?? 0 }
  const problem = cents == null ? 'Valor inválido. Use, por exemplo, 35,90.' : validatePayment(p)
  if (problem) {
    error.value = problem
    return
  }
  void run(`payment:${props.orderId}:${received.value}:${p.method}:${p.amount_cents}`,
    (k) => api.recordPayment(props.orderId, p, k), `Recebimento de ${formatCents(p.amount_cents)} registrado.`)
}

function reverse(e: PaymentEntry) {
  const problem = reversalProblem(reason.value)
  if (problem) {
    error.value = problem
    return
  }
  void run(`reverse:${e.id}`, (k) => api.reversePayment(e.id, reason.value.trim(), k), `Estorno de ${formatCents(e.amount_cents)} registrado.`)
}

onMounted(() => { void load() })
</script>

<template>
  <section class="payments" aria-label="Pagamentos do pedido">
    <p v-if="loading" class="muted">Carregando pagamentos…</p>
    <template v-else>
      <div class="row">
        <span>Recebido: <strong>{{ formatCents(received) }}</strong> de {{ formatCents(totalCents) }}</span>
        <span class="grow" />
        <button v-if="manage && !adding" class="btn" type="button" @click="openAdd">Registrar recebimento</button>
      </div>
      <ul v-if="entries.length" class="entries">
        <li v-for="e in entries" :key="e.id" :class="{ reversed: e.reversed_by }">
          <div class="row">
            <span>{{ e.kind === 'reversal' ? 'Estorno' : 'Recebimento' }} · {{ methodLabel[e.method] }}</span>
            <span class="grow" />
            <strong>{{ formatCents(e.amount_cents) }}</strong>
            <span class="muted">{{ timezone ? dateTimeIn(e.recorded_at, timezone) : timeHM(new Date(e.recorded_at)) }}</span>
          </div>
          <div v-if="e.reason" class="muted">Motivo: {{ e.reason }}</div>
          <div v-if="e.reversed_by" class="muted">Estornado</div>
          <template v-else-if="manage && e.kind === 'receipt'">
            <button v-if="reversing !== e.id" class="btn-link" type="button" @click="reversing = e.id; reason = ''; notice = ''">Estornar</button>
            <div v-else class="row">
              <label class="sr-only" :for="'reason-' + e.id">Motivo do estorno</label>
              <input :id="'reason-' + e.id" v-model="reason" class="input grow" maxlength="200" placeholder="Motivo do estorno" />
              <button class="btn btn-danger" type="button" :disabled="busy" @click="reverse(e)">Confirmar estorno</button>
              <button class="btn-link" type="button" :disabled="busy" @click="reversing = null">Voltar</button>
            </div>
          </template>
        </li>
      </ul>
      <p v-else class="muted">Nenhum pagamento registrado.</p>

      <form v-if="adding" class="add" @submit.prevent="record">
        <div class="row" role="group" aria-label="Forma de recebimento">
          <button v-for="(l, m) in methodLabel" :key="m" type="button" class="chip" :aria-pressed="method === m" @click="method = m">{{ l }}</button>
        </div>
        <label class="field">
          <span>Valor recebido (R$)</span>
          <input v-model="amount" class="input" inputmode="decimal" autocomplete="off" />
        </label>
        <div class="row">
          <button class="btn btn-primary" type="submit" :disabled="busy">Confirmar recebimento</button>
          <button class="btn-link" type="button" :disabled="busy" @click="adding = false">Voltar</button>
        </div>
      </form>
    </template>
    <p v-if="notice" class="alert alert-ok" role="status">{{ notice }}</p>
    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>
  </section>
</template>

<style scoped>
.payments { display: grid; gap: .5rem; padding-top: .5rem; border-top: 1px solid var(--line); }
.entries { list-style: none; margin: 0; padding: 0; display: grid; gap: .4rem; }
.entries li { display: grid; gap: .2rem; }
.reversed strong { text-decoration: line-through; opacity: .7; }
.add { display: grid; gap: .5rem; }
.field { display: grid; gap: .2rem; }
.input { min-width: 0; min-height: 40px; padding: .4rem .5rem; border: 1px solid var(--line); border-radius: var(--radius); background: var(--surface); }
.chip { min-height: 36px; padding: .3rem .75rem; border-radius: 999px; border: 1px solid var(--line); background: var(--surface); cursor: pointer; font-weight: 600; }
.chip[aria-pressed="true"] { background: var(--brand); color: #fff; border-color: var(--brand); }
</style>
