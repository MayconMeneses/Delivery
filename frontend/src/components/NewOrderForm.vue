<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { api, ApiError, newKey, type Address, type AddressSuggestion, type Customer } from '../lib/api'
import { applySuggestion, confirmMarker, emptyAddressForm, formPrecision, keepProvenance, precisionLabel } from '../lib/addressPick'
import AddressSearch from './AddressSearch.vue'
import MarkerPicker from './MarkerPicker.vue'
import { mapKey } from '../lib/mapConfig'
import { withIntent } from '../lib/intent'
import { feeHint, nextFee } from '../lib/deliveryFee'
import { addressLine, formatCents, parseReais, shortId } from '../lib/format'
import { paymentMethod } from '../lib/labels'

const emit = defineEmits<{ created: [message: string]; close: [] }>()

let formId = newKey() // identifica esta digitação; reenvios usam a mesma chave
const error = ref('')
const busy = ref(false)

// 1. Cliente
const q = ref('')
const results = ref<Customer[]>([])
const searching = ref(false)
const customer = ref<Customer | null>(null)
const newCustomer = reactive({ open: false, name: '', phone: '' })
let timer: ReturnType<typeof setTimeout> | undefined

watch(q, (v) => {
  clearTimeout(timer)
  if (v.trim().length < 2) {
    searching.value = false
    results.value = []
    return
  }
  searching.value = true // evita mostrar "nenhum cliente" antes da busca rodar
  timer = setTimeout(async () => {
    try {
      results.value = await api.searchCustomers(v.trim())
    } catch (e) {
      error.value = e instanceof Error ? e.message : 'Falha na busca.'
    } finally {
      searching.value = false
    }
  }, 300)
})

async function pickCustomer(c: Customer) {
  customer.value = c
  results.value = []
  q.value = ''
  addressId.value = ''
  await loadAddresses()
}

async function createCustomer() {
  if (!newCustomer.name.trim()) {
    error.value = 'Informe o nome do cliente.'
    return
  }
  await run(async () => {
    const c = await withIntent(`customer:${formId}`, (k) => api.createCustomer({ name: newCustomer.name.trim(), phone: newCustomer.phone.trim() }, k))
    newCustomer.open = false
    await pickCustomer(c)
  })
}

// 2. Endereço
const addresses = ref<Address[]>([])
const addressId = ref('')
const newAddress = reactive({ open: false, ...emptyAddressForm() })
// Sugestão escolhida explicitamente; se a pessoa editar rua/bairro/cidade/UF depois, a origem volta a ser manual.
const picked = ref<AddressSuggestion | null>(null)

function onPick(s: AddressSuggestion, numberHint: string) {
  Object.assign(newAddress, applySuggestion(newAddress, s, numberHint))
  picked.value = s
}
function clearPick() {
  Object.assign(newAddress, { lat: null, lng: null, location_confirmed: false, source: 'manual', source_ref: '' })
  picked.value = null
}
// Marcador manual: abre o mapa; só grava no formulário quando a pessoa confirma.
const markerOpen = ref(false)
const hasMap = mapKey() !== ''
function onMarker(lat: number, lng: number) {
  Object.assign(newAddress, confirmMarker(newAddress, lat, lng))
  markerOpen.value = false
}
watch(() => [newAddress.street, newAddress.district, newAddress.city, newAddress.state], () => {
  Object.assign(newAddress, keepProvenance(newAddress, picked.value))
  if (newAddress.source === 'manual') picked.value = null
})

async function loadAddresses() {
  if (!customer.value) return
  addresses.value = await api.listAddresses(customer.value.id)
  if (addresses.value.length === 1) addressId.value = addresses.value[0]!.id
  newAddress.open = addresses.value.length === 0
}

async function createAddress() {
  if (!customer.value) return
  if (!newAddress.street.trim() || !newAddress.city.trim() || !newAddress.state.trim()) {
    error.value = 'Rua, cidade e UF são obrigatórios.'
    return
  }
  await run(async () => {
    const a = await withIntent(`address:${formId}`, (k) =>
      api.addAddress(customer.value!.id, {
        street: newAddress.street.trim(), number: newAddress.number.trim(), complement: newAddress.complement.trim(),
        district: newAddress.district.trim(), city: newAddress.city.trim(), state: newAddress.state.trim().toUpperCase(),
        postal_code: newAddress.postal_code.trim(), reference: newAddress.reference.trim(),
        lat: newAddress.lat, lng: newAddress.lng, location_confirmed: newAddress.location_confirmed,
        source: newAddress.source, source_ref: newAddress.source_ref,
      }, k))
    addresses.value = [a, ...addresses.value]
    addressId.value = a.id
    Object.assign(newAddress, { open: false, ...emptyAddressForm() })
    picked.value = null
    markerOpen.value = false
  })
}
const selectedAddress = computed(() => addresses.value.find((a) => a.id === addressId.value))

// 3. Itens e pagamento
const items = ref([{ description: '', quantity: 1, price: '' }])
const fee = ref('')
// Taxa sugerida pela tabela para o endereço escolhido. undefined: ainda não se sabe (ou a busca falhou).
const suggested = ref<number | null | undefined>(undefined)
let autoFee = ''
watch(addressId, async (id) => {
  suggested.value = undefined
  // A sugestão do endereço anterior não pode ficar no campo enquanto a nova não chega.
  ;({ fee: fee.value, auto: autoFee } = nextFee(fee.value, autoFee, null))
  if (!id) return
  let cents: number | null
  try {
    cents = (await api.suggestedFee(id)).suggestion?.fee_cents ?? null
  } catch {
    return // sem sugestão, a pessoa digita; o pedido não depende disso
  }
  if (addressId.value !== id) return // trocou de endereço enquanto buscava
  suggested.value = cents
  ;({ fee: fee.value, auto: autoFee } = nextFee(fee.value, autoFee, cents))
})
const method = ref('pix')
const notes = ref('')

const parsed = computed(() => {
  const lines = items.value.map((i) => ({
    description: i.description.trim(),
    quantity: Math.trunc(Number(i.quantity)),
    unit_price_cents: parseReais(i.price),
  }))
  const feeCents = parseReais(fee.value) // em branco não vira zero: entrega grátis se escreve 0,00
  const valid = lines.length > 0 && feeCents !== null &&
    lines.every((l) => l.description && l.quantity >= 1 && l.unit_price_cents !== null)
  const subtotal = valid ? lines.reduce((s, l) => s + l.quantity * (l.unit_price_cents ?? 0), 0) : 0
  return { lines, feeCents: feeCents ?? 0, valid, subtotal, total: subtotal + (feeCents ?? 0) }
})

const ready = computed(() => !!customer.value && !!addressId.value && parsed.value.valid)

async function submit() {
  if (!ready.value || !customer.value) return
  await run(async () => {
    const o = await withIntent(`order:${formId}`, (k) => api.createOrder({
      customer_id: customer.value!.id,
      address_id: addressId.value,
      items: parsed.value.lines.map((l) => ({ description: l.description, quantity: l.quantity, unit_price_cents: l.unit_price_cents! })),
      delivery_fee_cents: parsed.value.feeCents,
      payment_method: method.value,
      notes: notes.value.trim() || undefined,
    }, k))
    formId = newKey()
    emit('created', `Pedido ${shortId(o.id)} registrado: ${formatCents(o.total_cents)}.`)
  })
}

async function run(fn: () => Promise<void>) {
  error.value = ''
  busy.value = true
  try {
    await fn()
  } catch (e) {
    error.value = e instanceof ApiError && e.isNetwork
      ? e.message + ' Pode tentar de novo: nada será duplicado.'
      : e instanceof Error ? e.message : 'Falha inesperada.'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="card stack" aria-labelledby="new-order-title">
    <div class="row">
      <h2 id="new-order-title" class="grow">Novo pedido</h2>
      <button class="btn-link" type="button" @click="emit('close')">Fechar</button>
    </div>
    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>

    <fieldset class="stack">
      <legend>1. Cliente</legend>
      <div v-if="customer" class="row">
        <strong class="grow">{{ customer.name }} <span class="muted">{{ customer.phone }}</span></strong>
        <button class="btn-link" type="button" @click="customer = null; addresses = []">Trocar</button>
      </div>
      <template v-else>
        <div class="field">
          <label for="q">Buscar por nome ou telefone</label>
          <input id="q" v-model="q" autocomplete="off" placeholder="Ex.: Maria ou 1199…" />
        </div>
        <p v-if="searching" class="muted">Buscando…</p>
        <ul v-if="results.length" class="list">
          <li v-for="c in results" :key="c.id">
            <button class="pick" type="button" @click="pickCustomer(c)">{{ c.name }} <span class="muted">{{ c.phone }}</span></button>
          </li>
        </ul>
        <p v-else-if="q.trim().length >= 2 && !searching" class="muted">Nenhum cliente encontrado.</p>
        <button v-if="!newCustomer.open" class="btn" type="button" @click="newCustomer.open = true">Cadastrar cliente</button>
        <div v-else class="grid2">
          <div class="field"><label for="nc-name">Nome</label><input id="nc-name" v-model="newCustomer.name" /></div>
          <div class="field"><label for="nc-phone">Telefone</label><input id="nc-phone" v-model="newCustomer.phone" inputmode="tel" /></div>
          <button class="btn" type="button" :disabled="busy" @click="createCustomer">Salvar cliente</button>
        </div>
      </template>
    </fieldset>

    <fieldset v-if="customer" class="stack">
      <legend>2. Endereço de entrega</legend>
      <div v-for="a in addresses" :key="a.id" class="row">
        <input :id="'addr-' + a.id" v-model="addressId" type="radio" name="address" :value="a.id" />
        <label :for="'addr-' + a.id" class="grow">
          {{ addressLine(a) }}
          <span v-if="a.reference" class="muted"> · {{ a.reference }}</span>
          <span v-if="a.quality === 'approximate'" class="warn"> · localização aproximada</span>
          <span v-else-if="a.quality === 'unverified'" class="warn"> · sem localização</span>
        </label>
      </div>
      <button v-if="!newAddress.open" class="btn" type="button" @click="newAddress.open = true">Novo endereço</button>
      <div v-else class="grid2">
        <div class="span2"><AddressSearch @pick="onPick" /></div>
        <p v-if="newAddress.source !== 'manual'" class="span2 picked">
          Escolhido: {{ picked?.label }}
          <button type="button" class="btn-link" @click="clearPick">usar preenchimento manual</button>
        </p>
        <div class="field"><label for="na-street">Rua</label><input id="na-street" v-model="newAddress.street" /></div>
        <div class="field"><label for="na-number">Número</label><input id="na-number" v-model="newAddress.number" /></div>
        <div class="field"><label for="na-comp">Complemento</label><input id="na-comp" v-model="newAddress.complement" /></div>
        <div class="field"><label for="na-district">Bairro</label><input id="na-district" v-model="newAddress.district" /></div>
        <div class="field"><label for="na-city">Cidade</label><input id="na-city" v-model="newAddress.city" /></div>
        <div class="field"><label for="na-state">UF</label><input id="na-state" v-model="newAddress.state" maxlength="2" /></div>
        <div class="field"><label for="na-cep">CEP</label><input id="na-cep" v-model="newAddress.postal_code" inputmode="numeric" maxlength="9" /></div>
        <div class="field span2"><label for="na-ref">Referência</label><input id="na-ref" v-model="newAddress.reference" placeholder="Ex.: portão azul, ao lado da padaria" /></div>
        <div class="span2 stack location">
          <p class="muted" role="status">Localização: {{ precisionLabel(formPrecision(newAddress, picked)) }}</p>
          <p v-if="!hasMap" class="muted">Mapa não configurado: a localização fica a da busca, ou sem localização.</p>
          <button v-else-if="!markerOpen" class="btn" type="button" @click="markerOpen = true">
            {{ newAddress.location_confirmed ? 'Mudar a porta no mapa' : 'Marcar a porta no mapa' }}
          </button>
          <MarkerPicker v-else :lat="newAddress.lat" :lng="newAddress.lng" :confirmed="newAddress.location_confirmed" @confirm="onMarker" @cancel="markerOpen = false" />
        </div>
        <button class="btn" type="button" :disabled="busy" @click="createAddress">Salvar endereço</button>
      </div>
      <p v-if="selectedAddress?.reference" class="muted">Referência: {{ selectedAddress.reference }}</p>
    </fieldset>

    <fieldset v-if="customer && addressId" class="stack">
      <legend>3. Itens e pagamento</legend>
      <div v-for="(it, i) in items" :key="i" class="item">
        <div class="field grow"><label :for="'it-d-' + i">Item</label><input :id="'it-d-' + i" v-model="it.description" /></div>
        <div class="field qty"><label :for="'it-q-' + i">Qtd.</label><input :id="'it-q-' + i" v-model.number="it.quantity" type="number" min="1" max="999" /></div>
        <div class="field price"><label :for="'it-p-' + i">Preço (R$)</label><input :id="'it-p-' + i" v-model="it.price" inputmode="decimal" placeholder="0,00" /></div>
        <button v-if="items.length > 1" class="btn-link" type="button" :aria-label="'Remover item ' + (i + 1)" @click="items.splice(i, 1)">Remover</button>
      </div>
      <button class="btn" type="button" @click="items.push({ description: '', quantity: 1, price: '' })">Adicionar item</button>
      <div class="grid2">
        <div class="field">
          <label for="fee">Taxa de entrega (R$)</label>
          <input id="fee" v-model="fee" inputmode="decimal" autocomplete="off" aria-describedby="fee-hint" />
          <p id="fee-hint" class="hint" :class="{ warn: suggested === null }" role="status">
            {{ suggested === undefined ? 'Para entrega grátis, escreva 0,00.' : feeHint(selectedAddress?.district ?? '', suggested, parseReais(fee)) }}
          </p>
        </div>
        <div class="field">
          <label for="method">Pagamento</label>
          <select id="method" v-model="method">
            <option v-for="(l, k) in paymentMethod" :key="k" :value="k">{{ l }}</option>
          </select>
        </div>
        <div class="field span2"><label for="notes">Observações</label><input id="notes" v-model="notes" maxlength="500" aria-describedby="notes-hint" /><span id="notes-hint" class="muted">Aparece no painel e para o entregador.</span></div>
      </div>
      <p class="total">
        Total: <strong>{{ parsed.valid ? formatCents(parsed.total) : '—' }}</strong>
        <span v-if="!parsed.valid" class="muted"> (confira itens, valores e taxa de entrega)</span>
      </p>
      <button class="btn btn-primary btn-big" type="button" :disabled="busy || !ready" @click="submit">
        {{ busy ? 'Registrando…' : 'Registrar pedido' }}
      </button>
    </fieldset>
  </section>
</template>

<style scoped>
.location p { margin: 0; }
.hint { margin: 0; font-size: .85rem; color: var(--ink-2); }
.hint.warn { color: var(--warn); }
fieldset { border: 1px solid var(--line); border-radius: var(--radius); padding: .75rem; margin: 0; }
legend { font-weight: 700; padding: 0 .3rem; }
.list { list-style: none; margin: 0; padding: 0; display: grid; gap: .25rem; }
.pick { width: 100%; text-align: left; padding: .55rem .6rem; border: 1px solid var(--line); border-radius: var(--radius); background: var(--surface); cursor: pointer; }
.pick:hover { border-color: var(--ink-2); }
.grid2 { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: .6rem; align-items: end; }
.span2 { grid-column: 1 / -1; }
.item { display: flex; gap: .5rem; align-items: end; flex-wrap: wrap; }
.item .grow { flex: 1 1 200px; }
.qty { width: 80px; }
.price { width: 130px; }
.total { font-size: 1.1rem; margin: 0; }
.warn { color: var(--warn); font-weight: 600; }
</style>
