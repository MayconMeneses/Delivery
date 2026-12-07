<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { api, type AddressSearchResult, type AddressSuggestion } from '../lib/api'
import { canPick, precisionLabel } from '../lib/addressPick'

const emit = defineEmits<{ pick: [s: AddressSuggestion, numberHint: string] }>()

const text = ref('')
const result = ref<AddressSearchResult | null>(null)
const loading = ref(false)
const failed = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
let seq = 0

watch(text, (v) => {
  clearTimeout(timer)
  const q = v.trim()
  if (q.length < 3) {
    result.value = null
    loading.value = false
    return
  }
  loading.value = true
  timer = setTimeout(() => void search(q), 300)
})

async function search(q: string) {
  const mine = ++seq
  try {
    const r = await api.searchAddress(q)
    if (mine !== seq) return // resposta antiga: ignora
    result.value = r
    failed.value = false
  } catch {
    if (mine !== seq) return
    result.value = null
    failed.value = true
  } finally {
    if (mine === seq) loading.value = false
  }
}

function choose(s: AddressSuggestion) {
  emit('pick', s, result.value?.number_hint ?? '')
  text.value = ''
  result.value = null
}

onBeforeUnmount(() => clearTimeout(timer))

const kindText: Record<string, string> = { street: 'Rua', locality: 'Bairro/localidade', correction: 'Correção do estabelecimento', provider: 'Provedor externo' }
</script>

<template>
  <div class="stack lai">
    <div class="field">
      <label for="lai-q">Buscar endereço</label>
      <input id="lai-q" v-model="text" type="search" autocomplete="off" aria-describedby="lai-hint"
        placeholder="Ex.: av dr antonio 250, rua das flores" />
      <p id="lai-hint" class="muted">Escolha uma sugestão ou preencha à mão. Nada é escolhido sozinho.</p>
    </div>
    <p class="muted" role="status" aria-live="polite">
      <template v-if="loading">Buscando…</template>
      <template v-else-if="failed">Busca indisponível agora. Preencha o endereço à mão.</template>
      <template v-else-if="result && result.suggestions.length === 0">Nenhuma sugestão. Preencha o endereço à mão.</template>
      <template v-else-if="result">{{ result.suggestions.length === 1 ? '1 sugestão.' : result.suggestions.length + ' sugestões.' }}</template>
    </p>
    <p v-if="result?.provider.status === 'unavailable'" class="warn">Provedor de mapas indisponível; mostrando só a base local.</p>
    <ul v-if="result && result.suggestions.length" class="suggestions">
      <li v-for="s in result.suggestions" :key="s.ref">
        <button type="button" class="suggestion" :disabled="!canPick(s)" @click="choose(s)">
          <span class="title">{{ s.label }}</span>
          <span class="muted">
            {{ kindText[s.kind] }} · {{ precisionLabel(s.lat == null ? 'unknown' : s.precision) }}
            <template v-if="s.matched_via && s.kind !== 'correction'"> · conhecido como "{{ s.matched_via }}"</template>
            <template v-if="s.strength === 'weak'"> · parecido, confira</template>
            <template v-if="!canPick(s)"> · indisponível até escolher o provedor</template>
          </span>
        </button>
      </li>
    </ul>
  </div>
</template>

<style scoped>
.suggestions { list-style: none; margin: 0; padding: 0; display: grid; gap: .35rem; }
.suggestion {
  width: 100%; text-align: left; display: grid; gap: .15rem; padding: .55rem .7rem;
  border: 1px solid var(--line); border-radius: var(--radius); background: var(--surface); color: inherit; font: inherit; cursor: pointer;
}
.suggestion:hover:not(:disabled) { border-color: var(--accent); }
.suggestion:disabled { cursor: not-allowed; opacity: .7; }
.title { font-weight: 600; overflow-wrap: anywhere; }
.warn { color: var(--warn); font-size: .9rem; }
</style>
