<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { downloadRecordsApi, errorMessage } from '../api'
import type { DownloadHistoryRecord, DownloadTaskDetail, DownloadTaskRecord } from '../types'
import { formatDateTime, taskDisplayTitle, taskStatusLabel, taskStatusTone, taskTypeLabel } from '../utils'
import AppIcon from '../components/AppIcon.vue'
import LoadingButton from '../components/LoadingButton.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import { useToastStore } from '../stores/toasts'

type Tab = 'tasks' | 'history'
const tabs: Tab[] = ['tasks', 'history']
const limit = 50
const { t } = useI18n()
const toast = useToastStore()
const tab = ref<Tab>('tasks')
const offsets = ref<Record<Tab, number>>({ tasks: 0, history: 0 })
const offset = computed(() => offsets.value[tab.value])
const taskRows = ref<DownloadTaskRecord[]>([])
const receiptRows = ref<DownloadHistoryRecord[]>([])
const total = ref(0)
const pages = computed(() => Math.max(1, Math.ceil(total.value / limit)))
const loading = ref(true)
const loadFailed = ref(false)
const expandedId = ref('')
const detail = ref<DownloadTaskDetail | null>(null)
const detailLoading = ref(false)
let listRequest: AbortController | undefined
let detailRequest: AbortController | undefined

function selectTab(next: Tab, focus = false) {
  tab.value = next
  if (focus) void nextTick(() => document.getElementById(`records-tab-${next}`)?.focus())
}

function tabKey(event: KeyboardEvent) {
  if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return
  event.preventDefault()
  selectTab(event.key === 'Home' ? 'tasks' : event.key === 'End' ? 'history' : tab.value === 'tasks' ? 'history' : 'tasks', true)
}

function closeDetails() {
  detailRequest?.abort()
  detailRequest = undefined
  expandedId.value = ''
  detail.value = null
  detailLoading.value = false
}

async function showDetails(taskId: string) {
  const wasOpen = expandedId.value === taskId
  closeDetails()
  if (wasOpen) return
  expandedId.value = taskId
  detailLoading.value = true
  const controller = new AbortController()
  detailRequest = controller
  try {
    const result = await downloadRecordsApi.task(taskId, controller.signal)
    if (detailRequest === controller) detail.value = result
  } catch (err) {
    if (detailRequest === controller) {
      closeDetails()
      toast.push(errorMessage(err), 'error', 6000)
    }
  } finally {
    if (detailRequest === controller) {
      detailRequest = undefined
      detailLoading.value = false
    }
  }
}

async function load() {
  const section = tab.value
  const start = offset.value
  listRequest?.abort()
  const controller = new AbortController()
  listRequest = controller
  closeDetails()
  loading.value = true
  loadFailed.value = false
  try {
    if (section === 'tasks') {
      const result = await downloadRecordsApi.tasks(limit, start, controller.signal)
      if (listRequest !== controller) return
      taskRows.value = result.tasks ?? []
      total.value = result.total ?? 0
    } else {
      const result = await downloadRecordsApi.history(limit, start, controller.signal)
      if (listRequest !== controller) return
      receiptRows.value = result.receipts ?? []
      total.value = result.total ?? 0
    }
    if (start > 0 && start >= total.value) {
      offsets.value[section] = Math.max(0, Math.ceil(total.value / limit) - 1) * limit
    }
  } catch (err) {
    if (listRequest === controller) {
      loadFailed.value = true
      toast.push(errorMessage(err), 'error', 6000)
    }
  } finally {
    if (listRequest === controller) {
      listRequest = undefined
      loading.value = false
    }
  }
}

function movePage(step: number) {
  const next = offset.value + step * limit
  if (!loading.value && next >= 0 && next < total.value) offsets.value[tab.value] = next
}

function itemStatus(status: string): string {
  if (status === 'skipped' || status === 'unknown') return t(`downloadRecords.phases.${status}`)
  return taskStatusLabel(status)
}

watch([tab, offset], () => void load(), { immediate: true })
onUnmounted(() => {
  listRequest?.abort()
  listRequest = undefined
  closeDetails()
})
</script>

<template>
  <PageHeader :title="t('nav.downloadRecords')" />
  <div class="download-record-tabs" role="tablist" :aria-label="t('nav.downloadRecords')" @keydown="tabKey">
    <button
      v-for="name in tabs"
      :id="`records-tab-${name}`"
      :key="name"
      class="btn"
      :class="{ primary: tab === name }"
      type="button"
      role="tab"
      :tabindex="tab === name ? 0 : -1"
      :aria-selected="tab === name"
      aria-controls="download-records-panel"
      @click="selectTab(name)"
    >
      {{ t(`downloadRecords.${name}`) }}
    </button>
  </div>

  <section
    id="download-records-panel"
    role="tabpanel"
    tabindex="0"
    :aria-labelledby="`records-tab-${tab}`"
    :aria-busy="loading"
  >
    <PageLoading v-if="loading" :rows="4" />
    <div v-else-if="loadFailed" class="empty">
      <strong>{{ t('downloadRecords.unavailable') }}</strong>
      <LoadingButton class="small" :loading="loading" @click="load">{{ t('common.actions.retry') }}</LoadingButton>
    </div>
    <div v-else-if="tab === 'tasks' && taskRows.length" class="table-wrap">
      <table class="download-record-table">
        <thead>
          <tr>
            <th scope="col">{{ t('downloadRecords.task') }}</th>
            <th scope="col">{{ t('downloadRecords.status') }}</th>
            <th scope="col">{{ t('downloadRecords.destination') }}</th>
            <th scope="col">{{ t('downloadRecords.createdAt') }}</th>
            <th scope="col">{{ t('downloadRecords.details') }}</th>
          </tr>
        </thead>
        <tbody>
          <template v-for="row in taskRows" :key="row.task_id">
            <tr>
              <td>
                <div class="task-cell-title">{{ taskDisplayTitle(row) }}</div>
                <div class="task-cell-meta">
                  <span>{{ taskTypeLabel(row.type) }}</span>
                  <span class="mono record-value">{{ row.task_id }}</span>
                </div>
              </td>
              <td><span class="badge status" :class="taskStatusTone(row.status)">{{ taskStatusLabel(row.status) }}</span></td>
              <td>
                <div>{{ row.storage_name || '—' }}</div>
                <div class="task-path">{{ row.path || '—' }}</div>
              </td>
              <td class="muted">{{ formatDateTime(row.created_at) }}</td>
              <td>
                <LoadingButton
                  class="small"
                  :aria-expanded="expandedId === row.task_id"
                  :loading="expandedId === row.task_id && detailLoading"
                  @click="showDetails(row.task_id)"
                >
                  <AppIcon :name="expandedId === row.task_id ? 'chevronDown' : 'chevronRight'" :size="14" />
                  {{ t('downloadRecords.inspect') }}
                </LoadingButton>
              </td>
            </tr>
            <tr v-if="expandedId === row.task_id">
              <td colspan="5" class="download-record-details">
                <div v-if="detailLoading" role="status">{{ t('downloadRecords.detailsLoading') }}</div>
                <ul v-else-if="detail?.items?.length">
                  <li v-for="item in detail.items" :key="item.index">
                    <div class="record-file-title">
                      <strong class="record-value">{{ item.name || '—' }}</strong>
                      <span class="badge status" :class="taskStatusTone(item.status)">{{ itemStatus(item.status) }}</span>
                    </div>
                    <dl class="record-source" v-if="item.source_chat_id || item.source_message_id != null">
                      <template v-if="item.source_chat_id">
                        <dt>{{ t('downloadRecords.chatId') }}</dt>
                        <dd class="mono record-value">{{ item.source_chat_id }}</dd>
                      </template>
                      <template v-if="item.source_message_id != null">
                        <dt>{{ t('downloadRecords.messageId') }}</dt>
                        <dd class="mono record-value">{{ item.source_message_id }}</dd>
                      </template>
                    </dl>
                  </li>
                </ul>
                <div v-else>{{ t('downloadRecords.emptyFiles') }}</div>
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>
    <div v-else-if="tab === 'history' && receiptRows.length" class="table-wrap">
      <table class="download-record-table receipt-table">
        <thead>
          <tr>
            <th scope="col">{{ t('downloadRecords.path') }}</th>
            <th scope="col">{{ t('downloadRecords.key') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="receipt in receiptRows" :key="receipt.key">
            <td class="mono record-value">{{ receipt.path }}</td>
            <td class="mono record-value muted">{{ receipt.key }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-else class="empty">
      <span class="empty-icon"><AppIcon name="inbox" :size="17" /></span>
      <strong>{{ t(tab === 'tasks' ? 'downloadRecords.emptyTasks' : 'downloadRecords.emptyHistory') }}</strong>
    </div>

    <div v-if="!loading && !loadFailed && total > 0" class="download-record-pages">
      <span class="muted" aria-live="polite">{{ t('downloadRecords.page', { page: offset / limit + 1, pages, total }) }}</span>
      <div class="actions">
        <LoadingButton class="small" :disabled="offset === 0" :loading="loading" @click="movePage(-1)">
          {{ t('downloadRecords.previous') }}
        </LoadingButton>
        <LoadingButton class="small" :disabled="offset + limit >= total" :loading="loading" @click="movePage(1)">
          {{ t('downloadRecords.next') }}
        </LoadingButton>
      </div>
    </div>
  </section>
</template>

<style scoped>
.download-record-tabs, .download-record-pages {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin: 0 0 12px;
}

.download-record-pages {
  justify-content: space-between;
  margin: 12px 0 0;
}

.download-record-table {
  min-width: 600px;
}

.receipt-table {
  min-width: min(100%, 400px);
  table-layout: fixed;
}

.record-value {
  overflow-wrap: anywhere;
}

.download-record-details {
  color: var(--text-2);
  background: var(--surface-muted);
}

.download-record-details ul {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 8px;
}

.record-file-title, .record-source {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 8px;
}

.record-source {
  color: var(--text-3);
  font-size: 12px;
  margin: 4px 0 0;
}

.record-source dd {
  margin: 0 12px 0 0;
}
</style>
