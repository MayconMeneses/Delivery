<script setup lang="ts">
import { ref } from 'vue'
import { api, type AddressMetrics } from '../lib/api'
import { errorLine, plural, precisionLine, sourceLine } from '../lib/addressMetrics'

// Carrega só quando a pessoa abre o quadro: é consulta, não operação do dia.
const days = ref(30)
const report = ref<AddressMetrics | null>(null)
const loading = ref(false)
const error = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    report.value = await api.addressMetrics(days.value)
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Falha ao carregar o relatório.'
  } finally {
    loading.value = false
  }
}

function toggled(e: Event) {
  if ((e.target as HTMLDetailsElement).open && !report.value) void load()
}
</script>

<template>
  <details class="card quality" @toggle="toggled">
    <summary><h2>Qualidade dos endereços</h2></summary>
    <div class="stack body">
      <label class="row period">
        Período
        <select v-model.number="days" :disabled="loading" @change="load">
          <option :value="7">últimos 7 dias</option>
          <option :value="30">últimos 30 dias</option>
          <option :value="90">últimos 90 dias</option>
        </select>
      </label>
      <p v-if="loading" class="muted" role="status">Carregando…</p>
      <p v-else-if="error" class="alert alert-error" role="alert">
        {{ error }} <button class="btn-link" type="button" @click="load">Tentar de novo</button>
      </p>
      <template v-else-if="report">
        <p>{{ sourceLine(report) }}</p>
        <p v-if="report.addresses.total">Localização: {{ precisionLine(report.addresses.by_precision) }}.</p>
        <p>
          Pontos da porta: {{ plural(report.observations.accepted, 'aceito', 'aceitos') }},
          {{ plural(report.observations.rejected, 'recusado', 'recusados') }},
          {{ report.observations.pending }} aguardando revisão.
          {{ plural(report.corrections, 'correção salva', 'correções salvas') }} pela loja.
        </p>
        <p>{{ errorLine(report) }}</p>
        <div v-if="report.cities.length" class="table-wrap">
          <table class="cities">
          <caption class="muted">Por cidade (endereços novos no período)</caption>
          <thead>
            <tr><th scope="col">Cidade</th><th scope="col">Novos</th><th scope="col">Na porta</th><th scope="col">Sem localização</th></tr>
          </thead>
          <tbody>
            <tr v-for="c in report.cities" :key="c.city + c.state">
              <td>{{ c.city }}<span v-if="c.state"> - {{ c.state }}</span></td>
              <td>{{ c.total }}</td>
              <td>{{ c.by_precision.point }}</td>
              <td>{{ c.by_precision.unknown }}</td>
            </tr>
          </tbody>
          </table>
        </div>
        <p class="muted small">
          "Erro medido" é a distância entre onde o endereço estava marcado e o ponto que o entregador salvou na porta,
          medida quando a loja aceitou o ponto.
        </p>
      </template>
    </div>
  </details>
</template>

<style scoped>
.quality { min-width: 0; max-width: 100%; }
.quality summary { cursor: pointer; list-style-position: inside; }
.quality summary h2 { display: inline; margin: 0; font-size: 1.05rem; }
.body { margin-top: .6rem; }
.body p { margin: 0; overflow-wrap: anywhere; }
.period { gap: .5rem; align-items: center; }
.cities { width: 100%; border-collapse: collapse; font-size: .95rem; }
.cities caption { text-align: left; padding-bottom: .3rem; }
.cities th, .cities td { text-align: left; padding: .35rem .4rem; border-top: 1px solid var(--line); }
.table-wrap { overflow-x: auto; max-width: 100%; }
.cities td:not(:first-child), .cities th:not(:first-child) { text-align: right; }
.cities td:first-child { overflow-wrap: break-word; }
.small { font-size: .85rem; }
</style>
