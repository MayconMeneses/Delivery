<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import TopBar from '../components/TopBar.vue'
import OrderCard from '../components/OrderCard.vue'
import NewOrderForm from '../components/NewOrderForm.vue'
import ObservationReview from '../components/ObservationReview.vue'
import RoutePlanner from '../components/RoutePlanner.vue'
import AddressQuality from '../components/AddressQuality.vue'
import { api, type BoardItem, type Courier } from '../lib/api'
import { timeHM } from '../lib/format'
import { can } from '../lib/session'

const items = ref<BoardItem[]>([])
const couriers = ref<Courier[]>([])
const loading = ref(true)
const error = ref('')
const notice = ref('')
const updatedAt = ref<Date | null>(null)
const showForm = ref(false)
const filter = ref<'all' | 'unassigned' | 'kitchen' | 'route'>('all')

const filters = [
  { id: 'all', label: 'Todos' },
  { id: 'unassigned', label: 'Sem entregador' },
  { id: 'kitchen', label: 'Em preparo' },
  { id: 'route', label: 'Em rota' },
] as const

type FilterId = (typeof filters)[number]['id']
function matches(i: BoardItem, id: FilterId): boolean {
  switch (id) {
    case 'unassigned': return i.delivery_status === 'pending'
    case 'kitchen': return ['received', 'preparing'].includes(i.status)
    case 'route': return ['picked_up', 'in_transit'].includes(i.delivery_status)
    default: return true
  }
}
const visible = computed(() => items.value.filter((i) => matches(i, filter.value)))
const count = (id: FilterId) => items.value.filter((i) => matches(i, id)).length

async function load() {
  try {
    const [board, cs] = await Promise.all([
      api.board(),
      can('couriers.read') ? api.couriers() : Promise.resolve([] as Courier[]),
    ])
    items.value = board
    couriers.value = cs
    error.value = ''
    updatedAt.value = new Date()
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Não foi possível carregar os pedidos.'
  } finally {
    loading.value = false
  }
}

function changed(message?: string) {
  notice.value = message ?? ''
  void load()
}

function created(message: string) {
  showForm.value = false
  changed(message)
}

// Atualização periódica enquanto a aba está visível (tempo real chega no M2).
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  void load()
  timer = setInterval(() => { if (document.visibilityState === 'visible') void load() }, 15000)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <TopBar title="Painel de pedidos" />
  <main class="panel">
    <div class="row toolbar">
      <div class="row" role="group" aria-label="Filtrar pedidos">
        <button v-for="f in filters" :key="f.id" class="chip" :aria-pressed="filter === f.id" type="button" @click="filter = f.id">
          {{ f.label }} <span class="n">{{ count(f.id) }}</span>
        </button>
      </div>
      <span class="grow" />
      <span v-if="updatedAt" class="muted">Atualizado às {{ timeHM(updatedAt) }}</span>
      <button class="btn" type="button" @click="load">Atualizar</button>
      <button v-if="can('orders.create') && !showForm" class="btn btn-primary" type="button" @click="showForm = true">Novo pedido</button>
    </div>

    <p v-if="notice" class="alert alert-ok" role="status">{{ notice }}</p>
    <p v-if="error" class="alert alert-error" role="alert">
      {{ error }} <button class="btn-link" type="button" @click="load">Tentar de novo</button>
    </p>

    <ObservationReview v-if="can('addresses.review_location')" />
    <AddressQuality v-if="can('addresses.review_location')" />
    <RoutePlanner v-if="can('routes.plan')" :items="items" :couriers="couriers" @applied="changed" />
    <NewOrderForm v-if="showForm" @created="created" @close="showForm = false" />

    <p v-if="loading" class="muted">Carregando pedidos…</p>
    <div v-else-if="!visible.length && !error" class="card empty">
      <strong>Nenhum pedido aqui.</strong>
      <span class="muted">{{ filter === 'all' ? 'Pedidos em aberto aparecem nesta tela.' : 'Nenhum pedido neste filtro.' }}</span>
    </div>
    <section v-else class="board" aria-label="Pedidos em aberto">
      <OrderCard v-for="i in visible" :key="i.id + ':' + i.version + ':' + i.delivery_version" :item="i" :couriers="couriers" @changed="changed" />
    </section>
  </main>
</template>

<style scoped>
.panel { max-width: 1280px; margin: 0 auto; padding: 1rem; display: grid; gap: 1rem; }
.toolbar { gap: .75rem; }
.chip { min-height: 36px; padding: .3rem .75rem; border-radius: 999px; border: 1px solid var(--line); background: var(--surface); cursor: pointer; font-weight: 600; }
.chip[aria-pressed="true"] { background: var(--brand); color: #fff; border-color: var(--brand); }
.n { opacity: .75; font-weight: 500; }
.board { display: grid; grid-template-columns: repeat(auto-fill, minmax(320px, 1fr)); gap: .75rem; align-items: start; }
.empty { display: grid; gap: .25rem; text-align: center; padding: 2rem 1rem; }
</style>
