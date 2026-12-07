<script setup lang="ts">
import { ref } from 'vue'
import { api, ApiError } from '../lib/api'
import { withIntent } from '../lib/intent'
import { GeoError, readDoorPoint, WEAK_ACCURACY_M } from '../lib/geo'

const props = defineProps<{ deliveryId: string }>()

type State = 'idle' | 'reading' | 'sending' | 'saved' | 'error'
const state = ref<State>('idle')
const message = ref('')

async function save() {
  state.value = 'reading'
  message.value = ''
  try {
    const p = await readDoorPoint()
    state.value = 'sending'
    // Uma intenção por entrega: se a rede cair, o reenvio usa a mesma chave e não duplica.
    await withIntent(`door:${props.deliveryId}`, (k) => api.recordLocation(props.deliveryId, p, k))
    state.value = 'saved'
    message.value = p.accuracy_m > WEAK_ACCURACY_M
      ? `Ponto salvo (precisão de ${Math.round(p.accuracy_m)} m, fraca). A loja vai revisar.`
      : `Ponto salvo (precisão de ${Math.round(p.accuracy_m)} m). A loja vai revisar.`
  } catch (e) {
    if (e instanceof ApiError && e.isConflict) {
      state.value = 'saved'
      message.value = 'O ponto desta entrega já foi salvo.'
      return
    }
    state.value = 'error'
    if (e instanceof GeoError) message.value = e.message
    else if (e instanceof ApiError && e.isNetwork) message.value = e.message + ' Toque de novo quando a conexão voltar; não será duplicado.'
    else message.value = e instanceof Error ? e.message : 'Falha inesperada.'
  }
}
</script>

<template>
  <div class="door">
    <button v-if="state !== 'saved'" class="btn btn-big" type="button" :disabled="state === 'reading' || state === 'sending'" @click="save">
      {{ state === 'reading' ? 'Lendo o GPS…' : state === 'sending' ? 'Enviando…' : 'Salvar localização da porta' }}
    </button>
    <p class="muted hint">Use na porta do cliente. Envia só este ponto, uma vez, para a loja achar o endereço da próxima vez. Não é rastreamento.</p>
    <p v-if="message" :class="state === 'error' ? 'alert alert-error' : 'alert alert-ok'" role="status" aria-live="polite">{{ message }}</p>
  </div>
</template>

<style scoped>
.door { display: grid; gap: .4rem; }
.hint { margin: 0; }
</style>
