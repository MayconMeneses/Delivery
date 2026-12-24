<script setup lang="ts">
// Link para o cliente acompanhar o pedido (D-12). O código só existe na resposta da criação, por
// isso o endereço fica na memória deste cartão: enviar e copiar usam o mesmo link.
import { computed, ref } from 'vue'
import { api, type OrderLink } from '../lib/api'
import { orderLinkUrl, whatsappNumber, whatsappUrl } from '../lib/orderLink'

const props = defineProps<{ orderId: string }>()

const link = ref<OrderLink | null>(null)
const busy = ref(false)
const error = ref('')
const note = ref('')
const manual = ref(false)

const url = computed(() => (link.value ? orderLinkUrl(location.origin, link.value.code) : ''))
const whatsapp = computed(() => (link.value ? whatsappUrl(link.value.customer_phone, link.value.store_name, url.value) : ''))
const hasPhone = computed(() => !!link.value && whatsappNumber(link.value.customer_phone) !== '')

async function run(fn: () => Promise<void>) {
  error.value = note.value = ''
  busy.value = true
  try {
    await fn()
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Falha inesperada.'
  } finally {
    busy.value = false
  }
}
const create = () => run(async () => {
  manual.value = false
  link.value = await api.createOrderLink(props.orderId)
})
const revoke = () => run(async () => {
  const { revoked } = await api.revokeOrderLinks(props.orderId)
  link.value = null
  manual.value = false
  note.value = revoked
    ? 'Links deste pedido cancelados. Quem abrir verá que o link não está mais disponível.'
    : 'Este pedido não tinha link valendo.'
})
async function copy() {
  error.value = note.value = ''
  try {
    await navigator.clipboard.writeText(url.value)
    note.value = 'Link copiado.'
  } catch {
    manual.value = true // navegador sem permissão: mostra o endereço para copiar à mão
  }
}
</script>

<template>
  <div class="link">
    <!-- Cancelar aparece mesmo sem link na memória: ele pode ter sido enviado antes ou por outra pessoa. -->
    <div v-if="!link" class="row">
      <button class="btn-link" type="button" :disabled="busy" @click="create">Link para o cliente</button>
      <button class="btn-link" type="button" :disabled="busy" @click="revoke">Cancelar links enviados</button>
    </div>
    <template v-else>
      <div class="row">
        <a class="btn" :href="whatsapp" target="_blank" rel="noopener noreferrer">Enviar no WhatsApp</a>
        <button class="btn" type="button" @click="copy">Copiar link</button>
        <button class="btn-link" type="button" :disabled="busy" @click="revoke">Cancelar link</button>
      </div>
      <p v-if="!hasPhone" class="muted">Cliente sem telefone válido: o WhatsApp vai pedir o contato.</p>
      <div v-if="manual" class="field">
        <label :for="'link-' + orderId">Copie o endereço</label>
        <input :id="'link-' + orderId" :value="url" readonly @focus="($event.target as HTMLInputElement).select()" />
      </div>
      <p class="muted">Mostra só o nome da loja, a situação do pedido e, com a localização ligada, onde está o entregador durante a entrega. Vale até 2 horas depois do fim e no máximo 48 horas.</p>
    </template>
    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>
    <p class="muted" role="status">{{ note }}</p>
  </div>
</template>

<style scoped>
.link { display: grid; gap: .4rem; justify-items: start; }
.link p { margin: 0; }
.link p:empty { display: none; }
.field { width: 100%; }
a.btn { color: inherit; text-decoration: none; }
</style>
