<script setup lang="ts">
// Equipe (D-14): quem entra no sistema, com qual perfil e com qual contato.
import { onMounted, ref } from 'vue'
import TopBar from '../components/TopBar.vue'
import AccessLinkBox from '../components/AccessLinkBox.vue'
import MemberForm from '../components/MemberForm.vue'
import { api, ApiError, type AccessLink, type Team, type TeamInput, type TeamMember } from '../lib/api'
import { plainError } from '../lib/errors'
import { withIntent } from '../lib/intent'
import { label, roleLabel } from '../lib/labels'
import { showPhone } from '../lib/team'

const team = ref<Team | null>(null)
const error = ref('')
const notice = ref('')
const formError = ref('')
const busy = ref(false)
// Uma coisa aberta por vez: 'new', ou a pessoa com o que se está fazendo com ela.
const open = ref<{ id: string; what: 'new' | 'edit' | 'deactivate' | 'link' } | null>(null)
const link = ref<AccessLink | null>(null)

const statusText: Record<TeamMember['status'], string> = { pending: 'Falta escolher a senha', active: 'Ativo', inactive: 'Desativado' }
const statusClass: Record<TeamMember['status'], string> = { pending: 'badge-pending', active: 'badge-ok', inactive: 'badge-bad' }

async function load() {
  try {
    team.value = await api.team()
    error.value = ''
  } catch (e) {
    error.value = plainError(e)
  }
}

function show(id: string, what: 'new' | 'edit' | 'deactivate' | 'link') {
  open.value = { id, what }
  notice.value = formError.value = error.value = ''
  link.value = null
}
function close() {
  open.value = null
  link.value = null
  formError.value = ''
}

/** Roda a ação; em conflito recarrega a lista, para a pessoa decidir sobre o cadastro atual. */
async function run(fn: () => Promise<void>, inForm = false) {
  busy.value = true
  formError.value = error.value = notice.value = ''
  try {
    await fn()
  } catch (e) {
    const message = plainError(e)
    if (e instanceof ApiError && e.isConflict && !inForm) await load()
    if (inForm) formError.value = message
    else error.value = message
  } finally {
    busy.value = false
  }
}

const create = (m: TeamInput) => run(async () => {
  const made = await withIntent(`team-new:${JSON.stringify(m)}`, (k) => api.createMember(m, k))
  // Daqui em diante a pessoa já existe: se o link falhar, ela aparece na lista com "Gerar link".
  open.value = null
  await load()
  await makeLink(made)
}, true)

async function makeLink(m: TeamMember) {
  try {
    link.value = await api.createAccessLink(m.user_id)
    open.value = { id: m.user_id, what: 'link' }
  } catch (e) {
    error.value = `Não deu para gerar o link de ${m.name}. ${plainError(e)}`
  }
}
const newLink = (m: TeamMember) => run(async () => { close(); await makeLink(m) })

const save = (m: TeamMember, next: TeamInput) => run(async () => {
  await withIntent(`team:${m.user_id}:${m.version}:${JSON.stringify(next)}`, (k) => api.updateMember(m, next, k))
  close()
  await load()
  notice.value = `Cadastro de ${next.name.trim()} gravado.`
}, true)

const setAccess = (m: TeamMember, action: 'deactivate' | 'reactivate') => run(async () => {
  await withIntent(`team-${action}:${m.user_id}:${m.version}`, (k) => api.setMemberAccess(m, action, k))
  close()
  await load()
  notice.value = action === 'deactivate' ? `${m.name} não entra mais no sistema.` : `${m.name} voltou a ter acesso, com a mesma senha.`
})

const disconnect = (m: TeamMember) => run(async () => {
  const { revoked } = await api.disconnectMember(m.user_id)
  notice.value = revoked ? `${m.name} saiu de todos os aparelhos.` : `${m.name} não estava em nenhum aparelho.`
})

onMounted(() => { void load() })
</script>

<template>
  <TopBar title="Equipe" />
  <main class="team stack">
    <p v-if="notice" class="alert alert-ok" role="status">{{ notice }}</p>
    <p v-if="error" class="alert alert-error" role="alert">{{ error }}</p>
    <div v-if="error && !team"><button class="btn" type="button" @click="load">Tentar de novo</button></div>
    <p v-if="!team && !error" class="muted">Carregando…</p>

    <template v-if="team">
      <section v-if="open?.what === 'new'" class="card" aria-labelledby="new-title">
        <h2 id="new-title">Nova pessoa</h2>
        <MemberForm :team="team" :busy="busy" :error="formError" @save="create" @cancel="close" />
      </section>
      <div v-else><button class="btn btn-primary" type="button" @click="show('', 'new')">Cadastrar pessoa</button></div>

      <ul class="list">
        <li v-for="m in team.members" :key="m.user_id" class="card">
          <div class="row">
            <h2 class="who">{{ m.name }}</h2>
            <span class="badge" :class="statusClass[m.status]">{{ statusText[m.status] }}</span>
          </div>
          <p class="muted contact">{{ label(roleLabel, m.role) }}<template v-if="m.phone"> · {{ showPhone(m.phone) }}</template><template v-if="m.email"> · {{ m.email }}</template></p>

          <AccessLinkBox v-if="open?.id === m.user_id && open.what === 'link' && link" :link="link" @close="close" />
          <MemberForm v-else-if="open?.id === m.user_id && open.what === 'edit'" :team="team" :member="m" :busy="busy" :error="formError"
            @save="save(m, $event)" @cancel="close" />
          <div v-else-if="open?.id === m.user_id && open.what === 'deactivate'" class="stack">
            <p class="flat">Desativar {{ m.name }}? A pessoa sai de todos os aparelhos agora e não entra mais. O histórico dela continua.</p>
            <div class="row">
              <button class="btn btn-danger" type="button" :disabled="busy" @click="setAccess(m, 'deactivate')">Desativar</button>
              <button class="btn-link" type="button" :disabled="busy" @click="close">Voltar</button>
            </div>
          </div>
          <div v-else-if="m.can_manage" class="row">
            <template v-if="m.status !== 'inactive'">
              <button class="btn" type="button" :disabled="busy" :aria-label="`Gerar link de acesso para ${m.name}`" @click="newLink(m)">{{ m.status === 'pending' ? 'Gerar link' : 'Esqueceu a senha' }}</button>
              <button class="btn-link" type="button" :disabled="busy" :aria-label="`Mudar o cadastro de ${m.name}`" @click="show(m.user_id, 'edit')">Mudar</button>
              <button v-if="m.status === 'active'" class="btn-link" type="button" :disabled="busy" :aria-label="`Desconectar os aparelhos de ${m.name}`" @click="disconnect(m)">Desconectar aparelhos</button>
              <button class="btn-link" type="button" :disabled="busy" :aria-label="`Desativar ${m.name}`" @click="show(m.user_id, 'deactivate')">Desativar</button>
            </template>
            <button v-else class="btn" type="button" :disabled="busy" :aria-label="`Reativar ${m.name}`" @click="setAccess(m, 'reactivate')">Reativar</button>
          </div>
        </li>
      </ul>
    </template>
  </main>
</template>

<style scoped>
.team { max-width: 760px; margin: 0 auto; padding: 1rem; grid-template-columns: minmax(0, 1fr); }
.team > p, .contact, .flat { margin: 0; }
.list { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: minmax(0, 1fr); gap: .75rem; }
.list > li { display: grid; grid-template-columns: minmax(0, 1fr); gap: .6rem; }
h2 { font-size: 1.05rem; margin: 0; }
.card > h2 { margin-bottom: .6rem; }
.who, .contact { overflow-wrap: anywhere; min-width: 0; }
.row .btn-link { min-height: 44px; }
</style>
