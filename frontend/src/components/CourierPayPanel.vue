<script setup lang="ts">
// Pagamento dos entregadores (D-07): o sistema só calcula e mostra; não paga ninguém.
import { computed, onMounted, reactive, ref } from 'vue'
import { api, ApiError, type FailedTrip, type PayKind, type PayReport, type PayRule } from '../lib/api'
import { withIntent } from '../lib/intent'
import { formatCents, parseReais, shortId } from '../lib/format'
import { payKindLabel, payRuleBody, payRuleProblem, reversalProblem, todayISO, tripPayProblem } from '../lib/finance'
import { can } from '../lib/session'

const from = ref(todayISO())
const to = ref(todayISO())
const report = ref<PayReport | null>(null)
const rules = ref<PayRule[]>([])
const error = ref('')
const notice = ref('')
const manage = can('finance.manage')
const current = computed(() => rules.value[0] ?? null)

const editing = ref(false)
const ruleForm = reactive({ kind: 'per_delivery' as PayKind, per: '', daily: '', busy: false, error: '' })
// Uma viagem por vez: pagar ou estornar.
const tripOpen = ref<string | null>(null)
const tripForm = reactive({ amount: '', reason: '', busy: false, error: '' })

const reais = (c: number) => (c / 100).toFixed(2).replace('.', ',')
const message = (e: unknown) => e instanceof ApiError && e.isNetwork ? e.message + ' Ao tentar de novo, nada será duplicado.'
  : e instanceof Error ? e.message : 'Falha inesperada.'

async function load() {
  try {
    const [r, rs] = await Promise.all([api.courierPay(from.value, to.value), api.payRules()])
    report.value = r
    rules.value = rs
    error.value = ''
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Não foi possível carregar o pagamento dos entregadores.'
  }
}

function openRule() {
  editing.value = true
  notice.value = ''
  const r = current.value
  ruleForm.kind = r?.kind ?? 'per_delivery'
  ruleForm.per = r && r.per_delivery_cents ? reais(r.per_delivery_cents) : ''
  ruleForm.daily = r && r.daily_cents ? reais(r.daily_cents) : ''
  ruleForm.error = ''
}

async function saveRule() {
  const per = ruleForm.per.trim() ? parseReais(ruleForm.per) : (ruleForm.kind === 'none' ? 0 : null)
  const daily = ruleForm.daily.trim() ? parseReais(ruleForm.daily) : (ruleForm.kind === 'daily_plus_per_delivery' ? null : 0)
  const problem = payRuleProblem(ruleForm.kind, per, daily)
  if (problem) {
    ruleForm.error = problem
    return
  }
  const body = payRuleBody(ruleForm.kind, per, daily)
  ruleForm.busy = true
  ruleForm.error = ''
  try {
    await withIntent(`pay-rule:${ruleForm.kind}:${body.per}:${body.daily}`, (k) => api.setPayRule(ruleForm.kind, body.per, body.daily, k))
    editing.value = false
    notice.value = 'Regra gravada. Vale para as entregas concluídas a partir de agora; as anteriores não mudam.'
    await load()
  } catch (e) {
    ruleForm.error = message(e)
  } finally {
    ruleForm.busy = false
  }
}

function openTrip(t: FailedTrip) {
  tripOpen.value = t.delivery_id
  notice.value = ''
  tripForm.amount = current.value?.per_delivery_cents ? reais(current.value.per_delivery_cents) : ''
  tripForm.reason = ''
  tripForm.error = ''
}

async function tripAction(t: FailedTrip) {
  const reversing = !!t.adjustment_id
  const amount = reversing ? 1 : parseReais(tripForm.amount)
  const problem = reversing ? reversalProblem(tripForm.reason) : tripPayProblem(amount, tripForm.reason)
  if (problem) {
    tripForm.error = problem
    return
  }
  tripForm.busy = true
  tripForm.error = ''
  try {
    if (reversing) {
      await withIntent(`trip-reverse:${t.adjustment_id}`, (k) => api.reverseTripPay(t.adjustment_id!, tripForm.reason.trim(), k))
      notice.value = `Pagamento da viagem de ${t.courier_name} estornado.`
    } else {
      await withIntent(`trip-pay:${t.delivery_id}`, (k) => api.payTrip(t.delivery_id, amount!, tripForm.reason.trim(), k))
      notice.value = `Viagem de ${t.courier_name} paga: ${formatCents(amount!)}.`
    }
    tripOpen.value = null
    await load()
  } catch (e) {
    tripForm.error = message(e)
    if (e instanceof ApiError && e.isConflict) void load()
  } finally {
    tripForm.busy = false
  }
}

defineExpose({ load })
onMounted(() => { void load() })
</script>

<template>
  <section class="card pay" aria-labelledby="pay-title">
    <h2 id="pay-title">Pagamento dos entregadores</h2>
    <p class="muted">O sistema só calcula; o pagamento é feito por vocês, fora do sistema.</p>

    <div class="row rule">
      <span>Regra atual: <strong>{{ current ? payKindLabel[current.kind] : 'nenhuma (sem cálculo)' }}</strong>
        <template v-if="current && current.kind !== 'none'">
          · {{ formatCents(current.per_delivery_cents) }} por entrega<template v-if="current.daily_cents"> + {{ formatCents(current.daily_cents) }} por dia</template>
        </template>
      </span>
      <span class="grow" />
      <button v-if="manage && !editing" class="btn" type="button" @click="openRule">Mudar regra</button>
    </div>
    <form v-if="editing" class="form" @submit.prevent="saveRule">
      <div class="row" role="group" aria-label="Forma de pagamento">
        <button v-for="(l, k) in payKindLabel" :key="k" type="button" class="chip" :aria-pressed="ruleForm.kind === k" @click="ruleForm.kind = k as PayKind">{{ l }}</button>
      </div>
      <div class="row">
        <label v-if="ruleForm.kind !== 'none'" class="field">
          <span>Valor por entrega (R$)</span>
          <input v-model="ruleForm.per" class="input" inputmode="decimal" autocomplete="off" />
        </label>
        <label v-if="ruleForm.kind === 'daily_plus_per_delivery'" class="field">
          <span>Diária (R$)</span>
          <input v-model="ruleForm.daily" class="input" inputmode="decimal" autocomplete="off" />
        </label>
      </div>
      <p class="muted">A nova regra vale a partir de agora. Entregas já concluídas continuam com o valor da regra da época.</p>
      <p v-if="ruleForm.error" class="alert alert-error" role="alert">{{ ruleForm.error }}</p>
      <div class="row">
        <button class="btn btn-primary" type="submit" :disabled="ruleForm.busy">Gravar regra</button>
        <button class="btn-link" type="button" :disabled="ruleForm.busy" @click="editing = false">Voltar</button>
      </div>
    </form>

    <div class="row period">
      <label class="field"><span>De</span><input v-model="from" type="date" class="input" @change="load" /></label>
      <label class="field"><span>Até</span><input v-model="to" type="date" class="input" @change="load" /></label>
    </div>

    <p v-if="notice" class="alert alert-ok" role="status">{{ notice }}</p>
    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>

    <template v-if="report">
      <p v-if="!report.couriers.length" class="muted">Nenhuma entrega concluída no período.</p>
      <ul v-else class="list">
        <li v-for="c in report.couriers" :key="c.courier_id" class="row">
          <strong>{{ c.name }}</strong>
          <span class="muted">
            {{ c.deliveries }} {{ c.deliveries === 1 ? 'entrega' : 'entregas' }} ({{ formatCents(c.per_delivery_cents) }})
            <template v-if="c.daily_cents"> · {{ c.days }} {{ c.days === 1 ? 'diária' : 'diárias' }} ({{ formatCents(c.daily_cents) }})</template>
            <template v-if="c.adjustments_cents"> · viagens pagas ({{ formatCents(c.adjustments_cents) }})</template>
          </span>
          <span class="grow" />
          <strong>{{ formatCents(c.total_cents) }}</strong>
        </li>
      </ul>

      <h3 v-if="report.failed_trips.length">Viagens sem sucesso</h3>
      <p v-if="report.failed_trips.length" class="muted">Não são pagas, a menos que o gerente decida pagar.</p>
      <ul class="list">
        <li v-for="t in report.failed_trips" :key="t.delivery_id">
          <div class="row">
            <strong>{{ shortId(t.order_id) }}</strong>
            <span>{{ t.courier_name }}</span>
            <span class="muted">{{ new Date(t.finished_at).toLocaleString('pt-BR') }} · {{ t.failure_reason || 'sem motivo' }}</span>
            <span class="grow" />
            <span v-if="t.adjustment_id" class="badge badge-ok">Paga {{ formatCents(t.paid_cents) }}</span>
            <span v-else-if="t.reversed" class="badge">Pagamento estornado</span>
            <span v-else class="badge">Não paga</span>
            <button v-if="manage && !t.reversed && tripOpen !== t.delivery_id" class="btn-link" type="button" @click="openTrip(t)">
              {{ t.adjustment_id ? 'Estornar' : 'Pagar viagem' }}
            </button>
          </div>
          <form v-if="tripOpen === t.delivery_id" class="form" @submit.prevent="tripAction(t)">
            <label v-if="!t.adjustment_id" class="field">
              <span>Valor da viagem (R$)</span>
              <input v-model="tripForm.amount" class="input" inputmode="decimal" autocomplete="off" />
            </label>
            <label class="field">
              <span>Motivo</span>
              <input v-model="tripForm.reason" class="input" maxlength="200" />
            </label>
            <p v-if="tripForm.error" class="alert alert-error" role="alert">{{ tripForm.error }}</p>
            <div class="row">
              <button class="btn" :class="t.adjustment_id ? 'btn-danger' : 'btn-primary'" type="submit" :disabled="tripForm.busy">
                {{ t.adjustment_id ? 'Confirmar estorno' : 'Confirmar pagamento' }}
              </button>
              <button class="btn-link" type="button" :disabled="tripForm.busy" @click="tripOpen = null">Voltar</button>
            </div>
          </form>
        </li>
      </ul>
    </template>
  </section>
</template>

<style scoped>
.pay { display: grid; gap: .6rem; }
h2 { font-size: 1.05rem; margin: 0; }
h3 { font-size: .95rem; margin: .4rem 0 0; }
.list { list-style: none; margin: 0; padding: 0; display: grid; gap: .6rem; }
.list > li { padding-top: .5rem; border-top: 1px solid var(--line); }
.form { display: grid; gap: .5rem; padding-top: .3rem; }
.field { display: grid; gap: .2rem; }
.input { min-width: 0; min-height: 40px; padding: .4rem .5rem; border: 1px solid var(--line); border-radius: var(--radius); background: var(--surface); }
.chip { min-height: 36px; padding: .3rem .75rem; border-radius: 999px; border: 1px solid var(--line); background: var(--surface); cursor: pointer; font-weight: 600; }
.chip[aria-pressed="true"] { background: var(--brand); color: #fff; border-color: var(--brand); }
</style>
