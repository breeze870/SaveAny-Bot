<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { errorMessage, systemApi } from '../api'
import type { SystemLogEntry } from '../types'

const { t, locale } = useI18n()
const entries = ref<SystemLogEntry[]>([])
const maximum = ref(256)
const problems = ref(false)
const busy = ref(false)
const error = ref('')
const loaded = ref(false)
const visible = computed(() => {
  const ids = new Set<string>()
  const rows = entries.value.filter((row) => {
    if (row.event !== 'running') {
      ids.add(row.id)
      return true
    }
    if (ids.has(row.id)) return false
    ids.add(row.id)
    return true
  })
  return problems.value ? rows.filter((r) => ['failed', 'timeout', 'warning'].includes(r.event)) : rows
})
let timer: number | undefined
let unmounted = false
async function refresh() {
  if (busy.value) return
  busy.value = true
  try {
    const data = await systemApi.logs()
    if (unmounted) return
    entries.value = data.entries
    maximum.value = data.capacity
    loaded.value = true
    error.value = ''
  } catch (err) {
    if (!unmounted) error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}
onMounted(() => {
  void refresh()
  timer = window.setInterval(() => { if (!document.hidden) void refresh() }, 5000)
})
onUnmounted(() => {
  unmounted = true
  window.clearInterval(timer)
})
const formatTime = (value: string) => new Intl.DateTimeFormat(locale.value, { dateStyle: 'short', timeStyle: 'medium' }).format(new Date(value))
const seconds = (value: number) => (value / 1000).toFixed(1) + ' s'
</script>

<template>
  <section id="system-logs" class="panel">
    <div class="panel-head log-head">
      <h2 class="panel-title">{{ t('system.logs.title') }}</h2>
      <button type="button" class="btn small" :disabled="busy" @click="refresh">{{ t('system.logs.refresh') }}</button>
    </div>
    <p class="muted">{{ t('system.logs.note', { n: maximum }) }}</p>
    <div class="log-filters">
      <button class="btn small" type="button" :aria-pressed="!problems" @click="problems = false">{{ t('system.logs.all') }}</button>
      <button class="btn small" type="button" :aria-pressed="problems" @click="problems = true">{{ t('system.logs.errors') }}</button>
      <span class="muted">{{ t('system.logs.live') }}</span>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-else-if="loaded && !visible.length" class="muted">{{ t('system.logs.empty') }}</p>
    <div v-if="visible.length" class="log-table" tabindex="0" :aria-label="t('system.logs.title')">
      <table>
        <thead><tr><th v-for="col in ['time','trace','stage','event','reason','elapsed']" :key="col" scope="col">{{ t('system.logs.' + col) }}</th></tr></thead>
        <tbody>
          <tr v-for="row in visible" :key="row.id + row.time + row.event">
            <td>{{ formatTime(row.time) }}</td>
            <td class="mono">{{ row.id.slice(-8) }}</td>
            <td>{{ t('system.logs.stages.' + row.stage) }}</td>
            <td><span class="badge" :class="['failed','timeout','warning'].includes(row.event) ? 'warning' : 'muted'">{{ t('system.logs.events.' + row.event) }}</span></td>
            <td>{{ row.reason ? t('system.logs.reasons.' + row.reason) : '—' }}</td>
            <td>{{ seconds(row.event === 'running' ? row.elapsed_ms + Math.max(0, Date.now() - Date.parse(row.time)) : row.elapsed_ms) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
.log-head,.log-filters { display:flex; flex-wrap:wrap; gap:8px; align-items:center; }
.log-filters { margin: 12px 0; }
.log-filters button[aria-pressed="true"] { font-weight: 700; text-decoration: underline; }
.log-table { overflow:auto; max-height:26rem; }
.log-table table { width:100%; border-collapse:collapse; text-align:left; }
.log-table th,.log-table td { padding:8px; border-bottom:1px solid var(--border); }
.log-table th { white-space:nowrap; }
.log-table td:first-child,.log-table td:last-child { white-space:nowrap; }
</style>
