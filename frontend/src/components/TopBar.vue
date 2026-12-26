<script setup lang="ts">
import { useRouter } from 'vue-router'
import { api, ApiError } from '../lib/api'
import { label, roleLabel } from '../lib/labels'
import { discardAll, unsent } from '../lib/courierQueue'
import { can, forgetSession, me } from '../lib/session'
import SubscriptionBanner from './SubscriptionBanner.vue'

defineProps<{ title: string }>()
const router = useRouter()

async function logout() {
  const left = unsent().length
  if (left && !window.confirm(`${left} ${left === 1 ? 'passo registrado ainda não foi enviado' : 'passos registrados ainda não foram enviados'}. ` +
    'Se sair agora, eles serão apagados deste aparelho e a loja não vai saber deles. Sair mesmo assim?')) return
  try {
    await api.logout()
  } catch (e) {
    // Sem rede o servidor não fica sabendo e a sessão continuaria valendo neste aparelho.
    if (e instanceof ApiError && e.isNetwork) {
      window.alert('Sem conexão. Para sair, conecte-se à internet e toque em Sair de novo.')
      return
    }
  }
  await discardAll()
  forgetSession()
  await router.replace({ name: 'login' })
}
</script>

<template>
  <header class="topbar">
    <div>
      <h1>{{ title }}</h1>
      <span class="muted">{{ me ? label(roleLabel, me.role) : '' }}</span>
    </div>
    <nav v-if="can('orders.read')" class="nav" aria-label="Seções">
      <RouterLink :to="{ name: 'panel' }">Pedidos</RouterLink>
      <RouterLink :to="{ name: 'history' }">Histórico</RouterLink>
      <RouterLink v-if="can('finance.read')" :to="{ name: 'finance' }">Financeiro</RouterLink>
      <RouterLink v-if="can('users.manage')" :to="{ name: 'team' }">Equipe</RouterLink>
    </nav>
    <div class="account">
      <RouterLink :to="{ name: 'password' }">Senha</RouterLink>
      <button class="btn-link" type="button" @click="logout">Sair</button>
    </div>
  </header>
  <SubscriptionBanner />
</template>

<style scoped>
.topbar { flex-wrap: wrap; row-gap: .25rem; }
.nav { display: flex; flex-wrap: wrap; gap: 0 .9rem; margin-left: auto; }
.account { display: flex; align-items: center; gap: .75rem; margin-left: auto; }
.account a, .account button { display: inline-flex; align-items: center; min-height: 44px; padding: 0 .25rem; color: #fff; }
.nav a { display: inline-flex; align-items: center; min-height: 44px; font-weight: 600; color: inherit; text-decoration: none; padding: .3rem 0; border-bottom: 2px solid transparent; }
.nav a.router-link-exact-active { border-bottom-color: #fff; }
</style>
