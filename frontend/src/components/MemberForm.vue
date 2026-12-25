<script setup lang="ts">
// Cadastro ou alteração de uma pessoa da equipe.
import { computed, reactive, ref, watch } from 'vue'
import type { Team, TeamInput, TeamMember } from '../lib/api'
import { label, roleLabel } from '../lib/labels'
import { memberProblem, roleHint, showPhone } from '../lib/team'

const props = defineProps<{ team: Team; member?: TeamMember; busy: boolean; error: string }>()
const emit = defineEmits<{ save: [TeamInput]; cancel: [] }>()

const form = reactive({
  name: props.member?.name ?? '', role: props.member?.role ?? '' as string,
  email: props.member?.email ?? '', phone: showPhone(props.member?.phone ?? ''), courier_id: '',
})
const problem = ref('')
const shown = computed(() => problem.value || props.error)
const id = props.member?.user_id ?? 'new'

// Entregador já cadastrado sem login: aproveita o nome e o telefone que a loja já tinha.
watch(() => form.courier_id, (cid) => {
  const c = props.team.unlinked_couriers.find((x) => x.id === cid)
  if (!c) return
  form.name = c.name
  if (c.phone) form.phone = showPhone(c.phone)
})

function submit() {
  const { courier_id, ...rest } = form
  problem.value = memberProblem(rest)
  if (problem.value) return
  emit('save', { ...rest, ...(form.role === 'courier' && courier_id ? { courier_id } : {}) })
}
</script>

<template>
  <form class="form" novalidate @submit.prevent="submit">
    <p v-if="shown" class="alert alert-error" role="alert">{{ shown }}</p>
    <div class="grid">
      <div class="field">
        <label :for="'role-' + id">Perfil</label>
        <select :id="'role-' + id" v-model="form.role" :aria-describedby="'role-hint-' + id">
          <option value="" disabled>Escolha</option>
          <option v-for="r in team.roles" :key="r" :value="r">{{ label(roleLabel, r) }}</option>
        </select>
        <span :id="'role-hint-' + id" class="muted">{{ roleHint[form.role] ?? '' }}</span>
      </div>
      <div v-if="!member && form.role === 'courier' && team.unlinked_couriers.length" class="field">
        <label :for="'courier-' + id">Já está no cadastro de entregadores?</label>
        <select :id="'courier-' + id" v-model="form.courier_id">
          <option value="">Não, é novo</option>
          <option v-for="c in team.unlinked_couriers" :key="c.id" :value="c.id">{{ c.name }}</option>
        </select>
      </div>
      <div class="field">
        <label :for="'name-' + id">Nome</label>
        <input :id="'name-' + id" v-model="form.name" maxlength="120" autocomplete="off" />
      </div>
      <div class="field">
        <label :for="'phone-' + id">Celular com DDD</label>
        <input :id="'phone-' + id" v-model="form.phone" type="tel" autocomplete="off" />
      </div>
      <div class="field">
        <label :for="'email-' + id">E-mail</label>
        <input :id="'email-' + id" v-model="form.email" type="email" autocapitalize="none" autocomplete="off" />
      </div>
    </div>
    <p class="muted">A pessoa entra com o celular ou o e-mail; basta um.</p>
    <p v-if="member && form.role !== member.role" class="muted">Ao trocar o perfil, a pessoa sai de todos os aparelhos e entra de novo.</p>
    <div class="row">
      <button class="btn btn-primary" type="submit" :disabled="busy">{{ member ? 'Gravar' : 'Cadastrar e gerar link' }}</button>
      <button class="btn-link" type="button" :disabled="busy" @click="emit('cancel')">Voltar</button>
    </div>
  </form>
</template>

<style scoped>
.form { display: grid; gap: .6rem; }
.form > p { margin: 0; }
.form .btn-link { min-height: 44px; }
.grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 200px), 1fr)); gap: .6rem; align-items: start; }
</style>
