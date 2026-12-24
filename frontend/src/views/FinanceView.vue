<script setup lang="ts">
// Financeiro do painel (M4, parte 3c): fechamento do dia e caixa dos entregadores.
import { onMounted, reactive, ref } from 'vue'
import TopBar from '../components/TopBar.vue'
import OrderPayments from '../components/OrderPayments.vue'
import CourierPayPanel from '../components/CourierPayPanel.vue'
import DeliveryFeesPanel from '../components/DeliveryFeesPanel.vue'
import { api, ApiError, type CourierCash, type DailyReport } from '../lib/api'
import { withIntent } from '../lib/intent'
import { formatCents, parseReais, shortId, timeHM } from '../lib/format'
import { divergenceLabel, handoverProblem, todayISO } from '../lib/finance'
import { methodLabel } from '../lib/payment'
import { can } from '../lib/session'
import { useLive } from '../lib/live'

const date = ref(todayISO())
const report = ref<DailyReport | null>(null)
const cash = ref<CourierCash[]>([])
const loading = ref(true)
const error = ref('')
const notice = ref('')
const updatedAt = ref<Date | null>(null)
const open = ref<string | null>(null)
const payPanel = ref<InstanceType<typeof CourierPayPanel> | null>(null)
const manage = can('finance.manage')
// Formulário de entrega de dinheiro aberto (um por vez).
const handing = ref<string | null>(null)
const form = reactive({ amount: '', note: '', busy: false, error: '' })

async function load() {
  try {
    const [r, c] = await Promise.all([api.daily(date.value || undefined), api.cashAll()])
    report.value = r
    cash.value = c
    error.value = ''
    updatedAt.value = new Date()
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Não foi possível carregar o financeiro.'
  } finally {
    loading.value = false
  }
}

function openHandover(c: CourierCash) {
  handing.value = c.courier_id
  notice.value = ''
  form.amount = (Math.max(0, c.in_hand_cents) / 100).toFixed(2).replace('.', ',')
  form.note = ''
  form.error = ''
}

async function handover(c: CourierCash) {
  const cents = parseReais(form.amount)
  const problem = handoverProblem(cents, c.in_hand_cents, form.note)
  if (problem) {
    form.error = problem
    return
  }
  form.busy = true
  form.error = ''
  try {
    await withIntent(`handover:${c.courier_id}:${c.handed_cents}:${cents}`,
      (k) => api.recordHandover(c.courier_id, cents!, form.note.trim(), k))
    notice.value = `${c.name} entregou ${formatCents(cents!)}.`
    handing.value = null
    await load()
  } catch (e) {
    // 422 aqui costuma ser o saldo que mudou entre abrir e confirmar: recarrega para mostrar o novo.
    form.error = e instanceof ApiError && e.isNetwork ? e.message + ' Ao tentar de novo, nada será duplicado.'
      : e instanceof Error ? e.message : 'Falha inesperada.'
    if (e instanceof ApiError && !e.isNetwork) void load()
  } finally {
    form.busy = false
  }
}

useLive(() => { void load(); void payPanel.value?.load() }, 30000)
onMounted(() => { void load() })
</script>

<template>
  <TopBar title="Financeiro" />
  <main class="finance">
    <div class="row toolbar">
      <label class="row">
        <span>Dia</span>
        <input v-model="date" type="date" class="input" @change="load" />
      </label>
      <span class="grow" />
      <span v-if="updatedAt" class="muted">Atualizado às {{ timeHM(updatedAt) }}</span>
      <button class="btn" type="button" @click="load">Atualizar</button>
    </div>

    <p v-if="notice" class="alert alert-ok" role="status">{{ notice }}</p>
    <p v-if="error" class="alert alert-error" role="alert">
      {{ error }} <button class="btn-link" type="button" @click="load">Tentar de novo</button>
    </p>
    <p v-if="loading" class="muted">Carregando…</p>

    <template v-if="report">
      <section class="card" aria-labelledby="totals-title">
        <h2 id="totals-title">Recebido no dia</h2>
        <p class="muted">Pela hora em que o sistema gravou, no fuso da loja ({{ report.timezone }}).</p>
        <dl class="totals">
          <div v-for="(l, m) in methodLabel" :key="m"><dt>{{ l }}</dt><dd>{{ formatCents(report.by_method[m]) }}</dd></div>
          <div><dt>Estornos</dt><dd>{{ formatCents(report.reversals_cents) }}</dd></div>
          <div class="net"><dt>Total líquido</dt><dd>{{ formatCents(report.net_cents) }}</dd></div>
          <div><dt>Dinheiro entregue pelos entregadores</dt><dd>{{ formatCents(report.handed_cents) }}</dd></div>
        </dl>
      </section>

      <section class="card" aria-labelledby="div-title">
        <h2 id="div-title">Para conferir <span class="n">{{ report.divergences.length }}</span></h2>
        <p v-if="!report.divergences.length" class="muted">Nada para conferir neste dia.</p>
        <ul v-else class="list">
          <li v-for="v in report.divergences" :key="v.order_id">
            <div class="row">
              <strong>{{ shortId(v.order_id) }}</strong>
              <span>{{ v.customer_name }}</span>
              <span class="badge badge-bad">{{ divergenceLabel[v.kind] ?? v.kind }}</span>
              <span class="grow" />
              <span>Recebido {{ formatCents(v.received_cents) }} de {{ formatCents(v.total_cents) }}</span>
            </div>
            <div class="row">
              <span v-if="v.courier_name" class="muted">Entregador: {{ v.courier_name }}</span>
              <span class="grow" />
              <button class="btn-link" type="button" :aria-expanded="open === v.order_id" @click="open = open === v.order_id ? null : v.order_id">
                {{ open === v.order_id ? 'Fechar pagamentos' : 'Ver pagamentos' }}
              </button>
            </div>
            <OrderPayments v-if="open === v.order_id" :order-id="v.order_id" :total-cents="v.total_cents" @changed="load" />
          </li>
        </ul>
      </section>
    </template>

    <section class="card" aria-labelledby="cash-title">
      <h2 id="cash-title">Dinheiro com os entregadores</h2>
      <p class="muted">Recebido em dinheiro (com estornos) menos o que já foi entregue à loja. Pix e cartão não entram.</p>
      <p v-if="!cash.length && !loading" class="muted">Nenhum entregador cadastrado.</p>
      <ul class="list">
        <li v-for="c in cash" :key="c.courier_id">
          <div class="row">
            <strong>{{ c.name }}</strong>
            <span class="grow" />
            <span v-if="c.in_hand_cents >= 0">Com ele: <strong>{{ formatCents(c.in_hand_cents) }}</strong></span>
            <span v-else class="warn">Entregou {{ formatCents(-c.in_hand_cents) }} a mais</span>
            <button v-if="manage && handing !== c.courier_id" class="btn" type="button" @click="openHandover(c)">Registrar entrega</button>
          </div>
          <div class="muted">
            Recebido {{ formatCents(c.received_cents) }} · entregue {{ formatCents(c.handed_cents) }}
            <template v-if="c.last_handover_at"> · última entrega {{ new Date(c.last_handover_at).toLocaleString('pt-BR') }}</template>
          </div>
          <form v-if="handing === c.courier_id" class="handover" @submit.prevent="handover(c)">
            <label class="field">
              <span>Valor entregue (R$)</span>
              <input v-model="form.amount" class="input" inputmode="decimal" autocomplete="off" />
            </label>
            <label class="field">
              <span>Observação (obrigatória se o valor for diferente de {{ formatCents(c.in_hand_cents) }})</span>
              <input v-model="form.note" class="input" maxlength="200" />
            </label>
            <p v-if="form.error" class="alert alert-error" role="alert">{{ form.error }}</p>
            <div class="row">
              <button class="btn btn-primary" type="submit" :disabled="form.busy">Confirmar entrega de dinheiro</button>
              <button class="btn-link" type="button" :disabled="form.busy" @click="handing = null">Voltar</button>
            </div>
          </form>
        </li>
      </ul>
    </section>

    <CourierPayPanel ref="payPanel" />
    <DeliveryFeesPanel />
  </main>
</template>

<style scoped>
.finance { max-width: 960px; margin: 0 auto; padding: 1rem; display: grid; gap: 1rem; }
.toolbar { gap: .75rem; }
h2 { font-size: 1.05rem; margin: 0; }
.card { display: grid; gap: .6rem; }
.totals { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: .5rem; margin: 0; }
.totals div { display: grid; gap: .1rem; }
.totals dt { opacity: .75; font-size: .9rem; }
.totals dd { margin: 0; font-weight: 700; font-size: 1.1rem; }
.net dd { color: var(--brand); }
.list { list-style: none; margin: 0; padding: 0; display: grid; gap: .75rem; }
.list > li { display: grid; gap: .3rem; padding-top: .6rem; border-top: 1px solid var(--line); }
.list > li:first-child { border-top: 0; padding-top: 0; }
.n { opacity: .75; font-weight: 500; }
.warn { color: var(--warn); font-weight: 600; }
.handover { display: grid; gap: .5rem; }
.field { display: grid; gap: .2rem; }
.input { min-width: 0; min-height: 40px; padding: .4rem .5rem; border: 1px solid var(--line); border-radius: var(--radius); background: var(--surface); }
</style>
