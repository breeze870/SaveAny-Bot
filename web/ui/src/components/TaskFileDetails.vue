<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { TaskFileItem } from '../types'
import TaskVideoThumbnail from './TaskVideoThumbnail.vue'
import { formatBytes, taskStatusLabel, taskStatusTone } from '../utils'

defineProps<{
  taskId: string
  items?: TaskFileItem[]
  loading?: boolean
}>()

const { t, te } = useI18n()

function progressBytes(item: TaskFileItem): number | undefined {
  switch (item.status) {
    case 'downloading':
    case 'transferring':
    case 'downloaded':
      return item.downloaded_bytes ?? 0
    case 'uploading':
    case 'retrying':
    case 'confirming':
      return item.uploaded_bytes ?? 0
    default:
      return undefined
  }
}

function progressText(item: TaskFileItem): string {
  const bytes = progressBytes(item)
  if (bytes === undefined) return item.size && item.size > 0 ? formatBytes(item.size) : '—'
  return item.size && item.size > 0
    ? `${formatBytes(bytes)} / ${formatBytes(item.size)}`
    : formatBytes(bytes)
}

function phaseLabel(status: string): string {
  const key = `tasks.fileDetails.phases.${status}`
  return te(key) ? t(key) : taskStatusLabel(status)
}

function phaseTone(status: string): string {
  if (['downloading', 'transferring', 'downloaded', 'uploading', 'retrying', 'confirming'].includes(status)) return 'info'
  if (status === 'unknown' || status === 'skipped') return 'muted'
  return taskStatusTone(status)
}
</script>

<template>
  <div v-if="loading" class="task-files-placeholder" role="status">{{ t('tasks.fileDetails.loading') }}</div>
  <ul v-else-if="items?.length" class="task-file-details">
    <li v-for="item in items" :key="item.index" class="task-file-details-item">
      <span class="task-file-details-name">
        <TaskVideoThumbnail v-if="item.video_preview" :task-id="taskId" :index="item.index" />
        <span>{{ item.name || t('tasks.fileDetails.unnamed', { index: item.index }) }}</span>
      </span>
      <span class="task-file-details-progress">{{ progressText(item) }}</span>
      <span class="badge status" :class="phaseTone(item.status)">{{ phaseLabel(item.status) }}</span>
      <span v-if="item.error" class="task-file-details-error">{{ item.error }}</span>
    </li>
  </ul>
  <div v-else class="task-files-placeholder">{{ t('tasks.fileDetails.empty') }}</div>
</template>

<style scoped>
.task-file-details {
  display: grid;
  gap: 0;
  padding: 0;
  margin: 0;
  list-style: none;
}

.task-file-details-item {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(7ch, max-content) max-content;
  align-items: center;
  gap: 3px 12px;
  min-width: 0;
  padding: 8px 0;
  border-bottom: 1px solid var(--line);
  font-size: 13px;
}

.task-file-details-item:last-child {
  border-bottom: 0;
}

.task-file-details-name,
.task-file-details-error {
  overflow-wrap: anywhere;
}

.task-file-details-name {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 8px;
}

.task-file-details-error {
  grid-column: 1 / -1;
  color: var(--danger);
}

.task-file-details-progress,
.task-files-placeholder {
  color: var(--text-3);
}

@media (max-width: 600px) {
  .task-file-details-name {
    grid-column: 1 / -1;
  }

  .task-file-details-progress {
    grid-column: 1 / 3;
  }
}
</style>
