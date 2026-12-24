<script setup lang="ts">
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref } from 'vue'
import type { MapPoint } from '../components/MapView.vue'
import { mapKey } from '../lib/mapConfig'
import { headline, isFinal, lookupOrder, refreshMs, steps, type CustomerView } from '../lib/orderLink'
import { ageText } from '../lib/tracking'

// O mapa pesa mais que o resto da página: só baixa quando há posição para mostrar.
const MapView = defineAsyncComponent(() => import('../components/MapView.vue'))
const hasMap = mapKey() !== ''

const view = ref<CustomerView | null>(null)
const checkedAt = ref('')
const problem = ref<'' | 'gone' | 'limited' | 'offline'>('')
const loading = ref(true)
let timer: ReturnType<typeof setTimeout> | undefined
let turn = 0

const step = computed(() => steps.findIndex((s) => s.status === view.value?.status))
const title = computed(() => (view.value ? headline[view.value.status] ?? 'Pedido em andamento' : ''))
const position = computed(() => view.value?.position)
const points = computed<MapPoint[]>(() => (position.value
  ? [{ lat: position.value.lat, lng: position.value.lng, kind: position.value.fresh ? 'courier' : 'stale',
      accuracyM: position.value.accuracy_m, label: 'Entregador' }]
  : []))
const done = computed(() => !!view.value && isFinal(view.value.status))

async function refresh() {
  clearTimeout(timer)
  const mine = ++turn
  loading.value = true
  const res = await lookupOrder(location.hash.slice(1))
  if (mine !== turn) return // outra consulta mais nova já começou
  loading.value = false
  if (res.kind === 'ok') {
    view.value = res.view
    problem.value = ''
    checkedAt.value = new Date().toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })
    if (isFinal(res.view.status)) return
  } else {
    problem.value = res.kind
    if (res.kind === 'gone') {
      view.value = null
      return
    }
  }
  if (!document.hidden) timer = setTimeout(refresh, refreshMs(view.value))
}

// Tela apagada ou outra aba: para de consultar; ao voltar, atualiza na hora.
function onVisibility() {
  if (document.hidden) clearTimeout(timer)
  else if (!done.value && problem.value !== 'gone') void refresh()
}
function onHash() {
  view.value = null
  problem.value = ''
  void refresh()
}

onMounted(() => {
  document.addEventListener('visibilitychange', onVisibility)
  window.addEventListener('hashchange', onHash)
  void refresh()
})
onBeforeUnmount(() => {
  clearTimeout(timer)
  document.removeEventListener('visibilitychange', onVisibility)
  window.removeEventListener('hashchange', onHash)
})
</script>

<template>
  <main class="page">
    <section v-if="view" class="card stack">
      <div>
        <p class="store">{{ view.store_name }}</p>
        <h1 role="status">{{ title }}</h1>
      </div>

      <p v-if="view.status === 'delivery_failed'" class="alert alert-warn">Fale com a loja para combinar uma nova entrega.</p>
      <p v-else-if="view.status === 'cancelled'" class="alert alert-warn">Se você não esperava por isso, fale com a loja.</p>
      <ol v-else-if="step >= 0" class="steps">
        <li v-for="(s, i) in steps" :key="s.status" :class="{ past: i < step || done, now: i === step && !done }"
          :aria-current="i === step ? 'step' : undefined">
          <span class="dot" aria-hidden="true" />
          <span>{{ s.label }}<span v-if="i < step" class="sr-only"> (concluído)</span></span>
        </li>
      </ol>

      <div v-if="hasMap && position !== undefined" class="where">
        <template v-if="position">
          <MapView :points="points" :view="{ lat: position.lat, lng: position.lng, zoom: 15 }" follow label="Mapa com a posição do entregador" />
          <p v-if="position.fresh" class="muted">Posição do entregador {{ ageText(position.age_seconds) }}.</p>
          <p v-else class="alert alert-warn">
            Última posição recebida {{ ageText(position.age_seconds) }}. O entregador pode não estar mais ali: o celular dele pode estar sem sinal.
          </p>
        </template>
        <p v-else class="muted">O mapa aparece aqui quando o entregador estiver a caminho só da sua entrega.</p>
      </div>

      <p v-if="problem" class="alert alert-warn" role="status">
        Sem conexão agora. Esta é a situação das {{ checkedAt }}; a página tenta de novo sozinha.
      </p>
      <p v-else class="muted">Conferido às {{ checkedAt }}.{{ done ? '' : ' A página se atualiza sozinha.' }}</p>
      <button v-if="!done" class="btn" type="button" :disabled="loading" @click="refresh">
        {{ loading ? 'Atualizando…' : 'Atualizar agora' }}
      </button>
    </section>

    <section v-else-if="problem === 'gone'" class="card stack">
      <h1 role="alert">Este link não está mais disponível</h1>
      <p>Ele pode ter vencido ou sido trocado. Peça um link novo à loja.</p>
    </section>

    <section v-else-if="problem" class="card stack">
      <h1 role="alert">{{ problem === 'limited' ? 'Muitas tentativas' : 'Não foi possível consultar agora' }}</h1>
      <p>{{ problem === 'limited' ? 'Aguarde alguns minutos e tente de novo.' : 'Confira sua internet e tente de novo.' }}</p>
      <button class="btn btn-primary btn-big" type="button" :disabled="loading" @click="refresh">
        {{ loading ? 'Consultando…' : 'Tentar de novo' }}
      </button>
    </section>

    <p v-else class="muted" role="status">Consultando seu pedido…</p>
  </main>
</template>

<style scoped>
.page { min-height: 100vh; display: grid; place-items: start center; padding: clamp(1rem, 6vh, 4rem) 1rem; }
.card { width: min(100%, 440px); padding: 1.5rem; gap: 1.25rem; }
.card p { margin: 0; }
.store { font-weight: 600; color: var(--ink-2); overflow-wrap: anywhere; }
h1 { font-size: 1.5rem; margin-top: .25rem; text-wrap: balance; }
.btn { min-height: 44px; }

.steps { list-style: none; margin: 0; padding: 0; }
.steps li { position: relative; display: flex; align-items: center; gap: .75rem; min-height: 44px; color: var(--ink-2); }
.steps li:not(:last-child)::after {
  content: ''; position: absolute; left: 7px; top: calc(50% + 11px); height: calc(100% - 22px); width: 2px; background: var(--line);
}
.steps li.past::after { background: var(--ok); }
.steps li:last-child::after { display: none; }
.dot { flex: none; width: 16px; height: 16px; border-radius: 50%; border: 2px solid #7b8794; background: var(--surface); }
.past .dot { background: var(--ok); border-color: var(--ok); }
.now .dot { border: 5px solid var(--accent); }
.now { color: var(--ink); font-weight: 700; }
.where { display: grid; gap: .5rem; }
</style>
