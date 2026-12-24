// Página do cliente (D-12): separada do painel de propósito. Não carrega o app da loja, não
// instala o service worker no aparelho do cliente e não usa a sessão.
import { createApp } from 'vue'
import OrderStatusPage from './OrderStatusPage.vue'
import '../styles.css'

createApp(OrderStatusPage).mount('#app')
