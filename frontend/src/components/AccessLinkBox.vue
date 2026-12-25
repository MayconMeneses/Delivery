<script setup lang="ts">
// Link de uso único para a pessoa escolher a senha. O código só existe na resposta da criação:
// fechou a caixa, só gerando outro.
import { computed, onMounted, ref } from 'vue'
import type { AccessLink } from '../lib/api'
import { accessLinkUrl, accessMessage, accessWhatsappUrl } from '../lib/team'

const props = defineProps<{ link: AccessLink }>()
defineEmits<{ close: [] }>()
const note = ref('')
const manual = ref(false)
const box = ref<HTMLElement>()
// A lista pode ser longa: leva a vista e o leitor de tela até o link recém-criado.
onMounted(() => {
  box.value?.focus({ preventScroll: true })
  box.value?.scrollIntoView({ block: 'nearest' })
})
const url = computed(() => accessLinkUrl(location.origin, props.link.code))
const whatsapp = computed(() => accessWhatsappUrl(props.link.phone, accessMessage(props.link.name, props.link.store_name, url.value)))

async function copy() {
  note.value = ''
  try {
    await navigator.clipboard.writeText(url.value)
    note.value = 'Link copiado.'
  } catch {
    manual.value = true // navegador sem permissão: mostra o endereço para copiar à mão
  }
}
</script>

<template>
  <div ref="box" class="access" role="group" tabindex="-1" :aria-label="`Link de acesso de ${link.name}`">
    <p><strong>Link de acesso de {{ link.name }}</strong></p>
    <p class="muted">Mande só para a própria pessoa. Vale por 24 horas e uma única vez; o link anterior deixou de valer.</p>
    <div class="row">
      <a class="btn" :href="whatsapp" target="_blank" rel="noopener noreferrer">Enviar no WhatsApp</a>
      <button class="btn" type="button" @click="copy">Copiar link</button>
      <button class="btn-link" type="button" @click="$emit('close')">Fechar</button>
    </div>
    <p v-if="!link.phone" class="muted">Sem celular no cadastro: o WhatsApp vai pedir o contato.</p>
    <div v-if="manual" class="field">
      <label for="access-url">Copie o endereço</label>
      <input id="access-url" :value="url" readonly @focus="($event.target as HTMLInputElement).select()" />
    </div>
    <p class="muted" role="status">{{ note }}</p>
  </div>
</template>

<style scoped>
.access { display: grid; gap: .5rem; padding: .75rem; border: 1px solid var(--line); border-radius: var(--radius); }
.access p { margin: 0; }
.access p:empty { display: none; }
.access .btn-link { min-height: 44px; }
a.btn { color: inherit; text-decoration: none; }
</style>
