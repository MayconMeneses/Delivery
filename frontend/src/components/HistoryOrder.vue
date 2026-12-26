<script setup lang="ts">
// Um pedido do histórico: só leitura, com os detalhes recolhidos.
import { computed, ref } from 'vue'
import type { HistoryItem } from '../lib/api'
import { addressLine, formatCents, shortId } from '../lib/format'
import { dateTimeIn, finishedLabel, statusBadge } from '../lib/history'
import { label, orderStatus, paymentMethod } from '../lib/labels'
import { can } from '../lib/session'
import OrderContents from './OrderContents.vue'
import OrderPayments from './OrderPayments.vue'

const props = defineProps<{ item: HistoryItem; timezone: string; courierName?: string }>()
const open = ref(false)
const o = computed(() => props.item)
</script>

<template>
  <li class="card order">
    <div class="row">
      <strong>{{ shortId(o.id) }}</strong>
      <span class="badge" :class="statusBadge(o.status)">{{ label(orderStatus, o.status) }}</span>
      <span class="muted">{{ dateTimeIn(o.created_at, timezone) }}</span>
      <span class="grow" />
      <strong>{{ formatCents(o.total_cents) }}</strong>
    </div>
    <div>
      <div class="name">{{ o.customer_name }}</div>
      <div class="muted">{{ addressLine(o.address) }}</div>
      <div v-if="o.cancel_reason" class="muted">Motivo do cancelamento: {{ o.cancel_reason }}</div>
      <div v-if="o.failure_reason" class="muted">Motivo: {{ o.failure_reason }}</div>
    </div>
    <button class="btn-link toggle" type="button" :aria-expanded="open" :aria-label="`${open ? 'Fechar' : 'Ver'} detalhes do pedido ${shortId(o.id)}`" @click="open = !open">
      {{ open ? 'Fechar detalhes' : 'Ver detalhes' }}
    </button>
    <div v-if="open" class="stack">
      <OrderContents :items="o.items" :notes="o.notes" />
      <div class="muted">
        <div v-if="o.address.reference">Ref.: {{ o.address.reference }}</div>
        <div>{{ label(paymentMethod, o.payment_method) }} · taxa de entrega {{ formatCents(o.delivery_fee_cents) }}</div>
        <div v-if="courierName">Entregador: <strong>{{ courierName }}</strong></div>
        <div v-if="o.finished_at">{{ finishedLabel[o.status] ?? 'Encerrado em' }} {{ dateTimeIn(o.finished_at, timezone) }}</div>
      </div>
      <OrderPayments v-if="can('finance.read')" :order-id="o.id" :total-cents="o.total_cents" :timezone="timezone" />
    </div>
  </li>
</template>

<style scoped>
.order { display: grid; grid-template-columns: minmax(0, 1fr); gap: .5rem; }
.order div { overflow-wrap: anywhere; }
.name { font-weight: 700; }
.toggle { justify-self: start; min-height: 44px; }
</style>
