<script setup lang="ts">
// Histórico de pedidos: período, busca e páginas. Não atualiza sozinho, para não tirar a pessoa da página.
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import TopBar from '../components/TopBar.vue'
import HistoryOrder from '../components/HistoryOrder.vue'
import { api, type Courier, type HistoryPage } from '../lib/api'
import { pageCount, periodProblem } from '../lib/history'
import { can } from '../lib/session'

// O que está nos campos; só vale depois de Buscar. A busca pode ter nome ou telefone: não vai para o endereço da página.
const form = reactive({ from: '', to: '', q: '' })
const applied = ref({ from: '', to: '', q: '' })
const page = ref<HistoryPage | null>(null)
const couriers = ref<Courier[]>([])
const loading = ref(true)
const problem = ref('')
const error = ref('')
// Marca de cada página já visitada; a primeira não tem marca.
const marks = ref<string[]>([''])
const list = ref<HTMLElement | null>(null)
let turn = 0
let retry = () => {}

const pages = computed(() => (page.value ? pageCount(page.value.total, page.value.page_size) : 1))
const courierName = (id?: string) => couriers.value.find((c) => c.id === id)?.name

async function load(query: { from: string; to: string; q: string }, nextMarks: string[], focus = false) {
  const mine = ++turn
  retry = () => void load(query, nextMarks, focus)
  loading.value = true
  try {
    const p = await api.orderHistory({ ...query, page: nextMarks[nextMarks.length - 1]! })
    if (mine !== turn) return // chegou depois de uma busca mais nova
    const firstLoad = !page.value
    page.value = p
    marks.value = nextMarks
    // As próximas páginas usam o período que o servidor respondeu: virar o dia não muda a lista.
    applied.value = { from: p.from, to: p.to, q: query.q }
    if (firstLoad && !form.from && !form.to) Object.assign(form, { from: p.from, to: p.to })
    error.value = ''
    if (focus) {
      await nextTick()
      list.value?.focus()
      list.value?.scrollIntoView({ block: 'start' })
    }
  } catch (e) {
    if (mine !== turn) return
    error.value = e instanceof Error ? e.message : 'Não foi possível carregar o histórico.'
  } finally {
    if (mine === turn) loading.value = false
  }
}

function search() {
  problem.value = periodProblem(form.from, form.to) ?? ''
  if (!problem.value) void load({ from: form.from, to: form.to, q: form.q.trim() }, [''])
}
const next = () => void load(applied.value, [...marks.value, page.value!.next], true)
const previous = () => void load(applied.value, marks.value.slice(0, -1), true)

onMounted(() => {
  void load(applied.value, [''])
  // Só para mostrar o nome do entregador; sem ele a lista continua útil.
  if (can('couriers.read')) api.couriers().then((cs) => { couriers.value = cs }, () => {})
})
</script>

<template>
  <TopBar title="Histórico de pedidos" />
  <main class="history">
    <form class="card filters" role="search" aria-label="Buscar pedidos" novalidate @submit.prevent="search">
      <div class="field">
        <label for="h-from">De</label>
        <input id="h-from" v-model="form.from" type="date" required :aria-invalid="!!problem" :aria-describedby="problem ? 'h-problem' : undefined" />
      </div>
      <div class="field">
        <label for="h-to">Até</label>
        <input id="h-to" v-model="form.to" type="date" required :aria-invalid="!!problem" :aria-describedby="problem ? 'h-problem' : undefined" />
      </div>
      <div class="field term">
        <label for="h-q">Cliente, telefone ou código do pedido</label>
        <input id="h-q" v-model="form.q" type="search" maxlength="100" autocomplete="off" />
      </div>
      <button class="btn btn-primary" type="submit">Buscar</button>
      <p v-if="problem" id="h-problem" class="alert alert-error wide" role="alert">{{ problem }}</p>
    </form>

    <p v-if="error" class="alert alert-error" role="alert">
      {{ error }} <button class="btn-link" type="button" @click="retry()">Tentar de novo</button>
    </p>

    <p class="muted" role="status">
      <template v-if="loading">Carregando pedidos…</template>
      <template v-else-if="page && !error">
        {{ page.total === 1 ? '1 pedido' : `${page.total} pedidos` }}<template v-if="applied.q"> na busca por “{{ applied.q }}”</template><template v-if="pages > 1"> · página {{ marks.length }} de {{ pages }}</template>
      </template>
    </p>

    <template v-if="page">
      <div v-if="!page.orders.length && !loading && !error" class="card empty">
        <strong>Nenhum pedido encontrado.</strong>
        <span class="muted">{{ applied.q ? 'Confira a busca ou aumente o período.' : 'Aumente o período para ver pedidos mais antigos.' }}</span>
      </div>
      <ul v-else ref="list" class="list" tabindex="-1" aria-label="Pedidos encontrados" :aria-busy="loading">
        <HistoryOrder v-for="o in page.orders" :key="o.id" :item="o" :timezone="page.timezone" :courier-name="courierName(o.courier_id)" />
      </ul>
      <nav v-if="marks.length > 1 || page.next" class="row pages" aria-label="Páginas do histórico">
        <button class="btn" type="button" :disabled="loading || marks.length === 1" @click="previous">Mais novos</button>
        <button class="btn" type="button" :disabled="loading || !page.next" @click="next">Mais antigos</button>
      </nav>
    </template>
  </main>
</template>

<style scoped>
.history { max-width: 960px; margin: 0 auto; padding: 1rem; display: grid; grid-template-columns: minmax(0, 1fr); gap: 1rem; }
.history p { margin: 0; }
.filters { display: grid; grid-template-columns: 10rem 10rem minmax(0, 1fr) auto; gap: .75rem; align-items: end; }
.filters input, .filters .btn, .pages .btn { min-height: 44px; }
.wide { grid-column: 1 / -1; }
.list { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: minmax(0, 1fr); gap: .75rem; }
.list[aria-busy="true"] { opacity: .6; }
.pages { justify-content: center; }
.empty { display: grid; gap: .25rem; text-align: center; padding: 2rem 1rem; }
@media (max-width: 720px) {
  .filters { grid-template-columns: repeat(auto-fit, minmax(min(9rem, 100%), 1fr)); }
  .term, .filters .btn { grid-column: 1 / -1; }
}
</style>
