<script setup lang="ts">
// Tabela de taxas de entrega por bairro ou localidade (D-13). O sistema só sugere no pedido.
import { onMounted, reactive, ref } from 'vue'
import { api, ApiError, type DeliveryFee, type DeliveryFeeTable } from '../lib/api'
import { plainError } from '../lib/errors'
import { withIntent } from '../lib/intent'
import { formatCents, parseReais } from '../lib/format'
import { feeProblem, feeText } from '../lib/deliveryFee'
import { can } from '../lib/session'

const table = ref<DeliveryFeeTable | null>(null)
const error = ref('')
const notice = ref('')
const manage = can('finance.manage')
// Um formulário por vez: lugar novo ('new'), troca de preço ou remoção (id da linha).
const open = ref<string | null>(null)
const removing = ref(false)
const form = reactive({ place: '', city: '', fee: '', busy: false, error: '' })

async function load() {
  try {
    table.value = await api.deliveryFees()
    error.value = ''
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Não foi possível carregar as taxas de entrega.'
  }
}

function openNew(place = '', city = table.value?.fees.at(-1)?.city ?? '') {
  Object.assign(form, { place, city, fee: '', error: '' })
  open.value = 'new'
  notice.value = ''
}
function openRow(f: DeliveryFee, remove: boolean) {
  Object.assign(form, { place: f.place, city: f.city, fee: feeText(f.fee_cents), error: '' })
  open.value = f.id
  removing.value = remove
  notice.value = ''
}

async function run(done: string, fn: () => Promise<unknown>) {
  form.busy = true
  form.error = ''
  try {
    await fn()
    open.value = null
    notice.value = done
    await load()
  } catch (e) {
    form.error = e instanceof ApiError && e.isNetwork ? e.message + ' Ao tentar de novo, nada será duplicado.'
      : plainError(e)
    if (e instanceof ApiError && e.isConflict && open.value !== 'new') {
      // Outra pessoa mudou: mostra o valor atual e deixa decidir de novo.
      const message = form.error
      open.value = null
      await load()
      error.value = message
    }
  } finally {
    form.busy = false
  }
}

function save(f?: DeliveryFee) {
  const problem = feeProblem(form.place, form.city, form.fee)
  if (problem) {
    form.error = problem
    return
  }
  const cents = parseReais(form.fee)!
  const done = `${form.place.trim()}: ${formatCents(cents)}. Vale para os próximos pedidos.`
  void run(done, () => f
    ? withIntent(`fee:${f.id}:${f.version}:${cents}`, (k) => api.setDeliveryFee(f, cents, k))
    : withIntent(`fee-new:${form.place.trim()}:${form.city.trim()}:${cents}`, (k) => api.createDeliveryFee(form.place.trim(), form.city.trim(), cents, k)))
}
const remove = (f: DeliveryFee) => void run(`${f.place} saiu da tabela.`,
  () => withIntent(`fee-remove:${f.id}:${f.version}`, (k) => api.removeDeliveryFee(f, k)))

onMounted(() => { void load() })
</script>

<template>
  <section class="card fees" aria-labelledby="fees-title">
    <h2 id="fees-title">Taxas de entrega por bairro</h2>
    <p class="muted">O valor aparece como sugestão no pedido; quem atende pode mudar. Pedidos já feitos não mudam.</p>
    <p v-if="notice" class="alert alert-ok" role="status">{{ notice }}</p>
    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>
    <div v-if="error && !table"><button class="btn" type="button" @click="load">Tentar de novo</button></div>

    <template v-if="table">
      <p v-if="!table.fees.length" class="muted">Nenhum preço cadastrado: a taxa é digitada em cada pedido.</p>
      <ul v-else class="list">
        <li v-for="f in table.fees" :key="f.id">
          <div class="row">
            <span class="grow place"><strong>{{ f.place }}</strong> <span class="muted">{{ f.city }}</span></span>
            <strong>{{ formatCents(f.fee_cents) }}</strong>
            <template v-if="manage && open !== f.id">
              <button class="btn-link" type="button" :aria-label="`Mudar o preço de ${f.place}, ${f.city}`" @click="openRow(f, false)">Mudar</button>
              <button class="btn-link" type="button" :aria-label="`Remover ${f.place}, ${f.city}`" @click="openRow(f, true)">Remover</button>
            </template>
          </div>
          <form v-if="open === f.id" class="form" @submit.prevent="removing ? remove(f) : save(f)">
            <p v-if="removing" class="flat">Remover {{ f.place }} da tabela? Os próximos pedidos ficam sem sugestão.</p>
            <label v-else class="field"><span>Nova taxa (R$)</span><input v-model="form.fee" class="input" inputmode="decimal" autocomplete="off" /></label>
            <p v-if="form.error" class="alert alert-error" role="alert">{{ form.error }}</p>
            <div class="row">
              <button class="btn" :class="removing ? 'btn-danger' : 'btn-primary'" type="submit" :disabled="form.busy">{{ removing ? 'Remover' : 'Gravar preço' }}</button>
              <button class="btn-link" type="button" :disabled="form.busy" @click="open = null">Voltar</button>
            </div>
          </form>
        </li>
      </ul>

      <template v-if="manage">
        <form v-if="open === 'new'" class="form" @submit.prevent="save()">
          <div class="new">
            <label class="field"><span>Bairro ou localidade</span><input v-model="form.place" class="input" maxlength="80" autocomplete="off" /></label>
            <label class="field"><span>Cidade</span><input v-model="form.city" class="input" maxlength="80" autocomplete="off" /></label>
            <label class="field"><span>Taxa (R$)</span><input v-model="form.fee" class="input" inputmode="decimal" autocomplete="off" /></label>
          </div>
          <p v-if="form.error" class="alert alert-error" role="alert">{{ form.error }}</p>
          <div class="row">
            <button class="btn btn-primary" type="submit" :disabled="form.busy">Gravar preço</button>
            <button class="btn-link" type="button" :disabled="form.busy" @click="open = null">Voltar</button>
          </div>
        </form>
        <div v-else><button class="btn" type="button" @click="openNew()">Adicionar bairro</button></div>

        <div v-if="table.unpriced.length">
          <h3>Bairros de clientes ainda sem preço</h3>
          <div class="row">
            <button v-for="u in table.unpriced" :key="u.place + u.city" class="btn" type="button" @click="openNew(u.place, u.city)">
              {{ u.place }} ({{ u.city }})
            </button>
          </div>
        </div>
      </template>
    </template>
  </section>
</template>

<style scoped>
.fees { display: grid; grid-template-columns: minmax(0, 1fr); gap: .6rem; }
.fees > p, .flat { margin: 0; }
h2 { font-size: 1.05rem; margin: 0; }
h3 { font-size: .95rem; margin: .4rem 0; }
.list { list-style: none; margin: 0; padding: 0; display: grid; gap: .6rem; }
.list > li { padding-top: .5rem; border-top: 1px solid var(--line); }
.place { flex: 1 1 180px; min-width: 0; overflow-wrap: break-word; } /* nome comprido: valor e botões descem de linha */
.form { display: grid; gap: .5rem; padding-top: .3rem; }
.new { display: grid; grid-template-columns: repeat(auto-fit, minmax(160px, 1fr)); gap: .5rem; }
.field { display: grid; gap: .2rem; }
.input { min-width: 0; min-height: 40px; padding: .4rem .5rem; border: 1px solid var(--line); border-radius: var(--radius); background: var(--surface); }
.btn { max-width: 100%; overflow-wrap: anywhere; }
</style>
