import { createRouter, createWebHistory } from 'vue-router'
import { homeFor, loadMe, me } from './lib/session'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', redirect: '/painel' },
    { path: '/login', name: 'login', component: () => import('./views/LoginView.vue'), meta: { public: true } },
    { path: '/acesso', name: 'access', component: () => import('./views/AccessView.vue'), meta: { public: true } },
    { path: '/painel', name: 'panel', component: () => import('./views/PanelView.vue'), meta: { roles: ['owner', 'manager', 'dispatcher', 'attendant', 'auditor'] } },
    { path: '/historico', name: 'history', component: () => import('./views/HistoryView.vue'), meta: { roles: ['owner', 'manager', 'dispatcher', 'attendant', 'auditor'] } },
    { path: '/financeiro', name: 'finance', component: () => import('./views/FinanceView.vue'), meta: { roles: ['owner', 'manager', 'auditor'] } },
    { path: '/equipe', name: 'team', component: () => import('./views/TeamView.vue'), meta: { roles: ['owner', 'manager'] } },
    { path: '/entregador', name: 'courier', component: () => import('./views/CourierView.vue'), meta: { roles: ['courier'] } },
    { path: '/senha', name: 'password', component: () => import('./views/PasswordView.vue') },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})

// A interface esconde o que o perfil não pode fazer, mas quem decide é o backend.
router.beforeEach(async (to) => {
  if (to.meta.public) return true
  const current = me.value ?? (await loadMe().catch(() => null))
  if (!current) return { name: 'login' }
  const roles = to.meta.roles as string[] | undefined
  if (roles && !roles.includes(current.role)) return homeFor(current.role)
  return true
})
