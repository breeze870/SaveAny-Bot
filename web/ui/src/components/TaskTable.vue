<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { formatBytes, formatDateTime, taskDisplayTitle, taskStatusLabel, taskStatusTone, taskTypeLabel } from '../utils'
import type { TaskFileItem, TaskItem } from '../types'
import AppIcon from './AppIcon.vue'
import LoadingButton from './LoadingButton.vue'
import TaskFileDetails from './TaskFileDetails.vue'
import TaskVideoThumbnail from './TaskVideoThumbnail.vue'

const { t } = useI18n()

withDefaults(
  defineProps<{
    tasks: TaskItem[]
    busyId?: string
    emptyText?: string
    expandedTaskId?: string
    fileDetails?: TaskFileItem[]
    fileDetailsLoading?: boolean
  }>(),
  {
    busyId: '',
    emptyText: '',
  },
)

const emit = defineEmits<{
  cancel: [taskId: string]
  metadata: [taskId: string]
  remove: [taskId: string]
  retry: [taskId: string]
  toggleFiles: [taskId: string]
}>()

function hasFileDetails(task: TaskItem): boolean {
  return task.type === 'tgfiles' && (task.file_count ?? 0) > 1
}

function canRetry(task: TaskItem): boolean {
  return task.type === 'tgfiles' && (task.status === 'failed' || task.status === 'partial')
}

function isActive(status: string): boolean {
  return status === 'queued' || status === 'running'
}

function progressPercent(task: TaskItem): number {
  const percent = task.progress?.percent
  if (typeof percent === 'number' && Number.isFinite(percent)) {
    return Math.max(0, Math.min(100, percent))
  }
  return 0
}

function progressText(task: TaskItem): string {
  const progress = task.progress
  if (!progress) {
    return '—'
  }
  const parts: string[] = []
  if (typeof progress.percent === 'number') {
    parts.push(`${progress.percent.toFixed(1)}%`)
  }
  if (progress.total_bytes) {
    parts.push(`${formatBytes(progress.downloaded_bytes)} / ${formatBytes(progress.total_bytes)}`)
  } else if (progress.total_files) {
    parts.push(t('tasks.progress.files', { done: progress.downloaded_files ?? 0, total: progress.total_files }))
  }
  return parts.join(t('tasks.progress.separator')) || '—'
}
</script>

<template>
  <div class="task-table">
  <div class="table-wrap task-table-wrap">
    <table>
      <thead>
        <tr>
          <th>{{ t('tasks.table.task') }}</th>
          <th>{{ t('tasks.table.status') }}</th>
          <th>{{ t('tasks.table.storagePath') }}</th>
          <th>{{ t('tasks.table.progress') }}</th>
          <th>{{ t('tasks.table.createdAt') }}</th>
          <th>{{ t('tasks.table.actions') }}</th>
        </tr>
      </thead>
      <tbody>
        <template v-for="task in tasks" :key="task.task_id">
        <tr>
          <td>
            <div class="task-title-with-preview">
              <TaskVideoThumbnail v-if="task.video_preview" :task-id="task.task_id" :index="1" />
              <div class="task-cell-title">{{ taskDisplayTitle(task) }}</div>
            </div>
            <div class="task-cell-meta">
              <span v-if="taskDisplayTitle(task) !== taskTypeLabel(task.type)">{{ taskTypeLabel(task.type) }}</span>
              <span class="mono">{{ task.task_id }}</span>
            </div>
            <LoadingButton
              v-if="hasFileDetails(task)"
              class="small task-files-toggle"
              :aria-expanded="expandedTaskId === task.task_id"
              :loading="expandedTaskId === task.task_id && fileDetailsLoading"
              @click="emit('toggleFiles', task.task_id)"
            >
              <AppIcon :name="expandedTaskId === task.task_id ? 'chevronDown' : 'chevronRight'" :size="14" />
              {{ t('tasks.fileDetails.toggle', { count: task.file_count }) }}
            </LoadingButton>
            <div v-if="task.error" class="field-error">{{ task.error }}</div>
            <div v-if="task.failed_items?.length" class="task-failed">
              <div class="task-failed-title">{{ t('tasks.failedFiles') }} ({{ task.failed_count ?? task.failed_items.length }})</div>
              <ul class="task-failed-items">
                <li v-for="item in task.failed_items" :key="item.index">
                  <span class="task-failed-name">{{ item.name }}</span>
                  <span v-if="item.error" class="task-failed-reason">{{ item.error }}</span>
                </li>
              </ul>
            </div>
          </td>
          <td>
            <span class="badge status" :class="taskStatusTone(task.status)">
              {{ taskStatusLabel(task.status) }}
            </span>
          </td>
          <td>
            <div>{{ task.storage_name || '—' }}</div>
            <div class="task-path">{{ task.path || t('tasks.table.rootPath') }}</div>
          </td>
          <td style="min-width: 170px">
            <div v-if="task.status === 'running'" class="progress">
              <div class="progress-bar" :style="{ width: `${progressPercent(task)}%` }"></div>
            </div>
            <div class="task-cell-meta">{{ progressText(task) }}</div>
          </td>
          <td class="muted" style="white-space: nowrap">{{ formatDateTime(task.created_at) }}</td>
          <td>
            <div class="actions">
              <button
                v-if="isActive(task.status)"
                class="btn small"
                type="button"
                :disabled="busyId === task.task_id"
                @click="emit('cancel', task.task_id)"
              >
                <AppIcon name="close" :size="14" />
                {{ t('common.actions.cancel') }}
              </button>
              <button
                v-if="canRetry(task)"
                class="btn small"
                type="button"
                :disabled="busyId === task.task_id"
                @click="emit('retry', task.task_id)"
              >
                <AppIcon name="refresh" :size="14" />
                {{ t('common.actions.retry') }}
              </button>
              <button
                v-if="task.metadata_available"
                class="btn small"
                type="button"
                :disabled="busyId === task.task_id"
                @click="emit('metadata', task.task_id)"
              >
                <AppIcon name="file" :size="14" />
                {{ t('tasks.metadata') }}
              </button>
              <button
                v-if="!isActive(task.status)"
                class="btn small danger"
                type="button"
                :disabled="busyId === task.task_id"
                @click="emit('remove', task.task_id)"
              >
                <AppIcon name="trash" :size="14" />
                {{ t('common.actions.delete') }}
              </button>
            </div>
          </td>
        </tr>
        <tr v-if="expandedTaskId === task.task_id">
          <td class="task-file-details-cell" colspan="6">
            <TaskFileDetails :task-id="task.task_id" :items="fileDetails" :loading="fileDetailsLoading" />
          </td>
        </tr>
        </template>
        <tr v-if="tasks.length === 0">
          <td colspan="6" class="empty">
            <span class="empty-icon"><AppIcon name="inbox" :size="17" /></span>
            <strong>{{ emptyText || t('tasks.empty') }}</strong>
          </td>
        </tr>
      </tbody>
    </table>
  </div>

  <div class="task-mobile-list">
    <article v-for="task in tasks" :key="task.task_id" class="task-mobile-card">
      <div class="task-mobile-head">
        <div class="task-title-with-preview">
          <TaskVideoThumbnail v-if="task.video_preview" :task-id="task.task_id" :index="1" />
          <div class="task-mobile-title">{{ taskDisplayTitle(task) }}</div>
        </div>
        <span class="badge status" :class="taskStatusTone(task.status)">
          {{ taskStatusLabel(task.status) }}
        </span>
      </div>
      <div class="task-mobile-meta">
        <span v-if="taskDisplayTitle(task) !== taskTypeLabel(task.type)">{{ taskTypeLabel(task.type) }}</span>
        <span class="mono">{{ task.task_id }}</span>
      </div>
      <div class="task-mobile-target">
        {{ task.storage_name || t('tasks.table.noStorage') }}
        <span class="task-path">{{ task.path || t('tasks.table.rootPath') }}</span>
      </div>
      <div v-if="task.error" class="field-error">{{ task.error }}</div>
      <div v-if="task.failed_items?.length" class="task-failed">
        <div class="task-failed-title">{{ t('tasks.failedFiles') }} ({{ task.failed_count ?? task.failed_items.length }})</div>
        <ul class="task-failed-items">
          <li v-for="item in task.failed_items" :key="item.index">
            <span class="task-failed-name">{{ item.name }}</span>
            <span v-if="item.error" class="task-failed-reason">{{ item.error }}</span>
          </li>
        </ul>
      </div>
      <div v-if="task.status === 'running'" class="task-mobile-progress">
        <div class="progress">
          <div class="progress-bar" :style="{ width: `${progressPercent(task)}%` }"></div>
        </div>
        <span>{{ progressText(task) }}</span>
      </div>
      <LoadingButton
        v-if="hasFileDetails(task)"
        class="small task-files-toggle"
        :aria-expanded="expandedTaskId === task.task_id"
        :loading="expandedTaskId === task.task_id && fileDetailsLoading"
        @click="emit('toggleFiles', task.task_id)"
      >
        <AppIcon :name="expandedTaskId === task.task_id ? 'chevronDown' : 'chevronRight'" :size="14" />
        {{ t('tasks.fileDetails.toggle', { count: task.file_count }) }}
      </LoadingButton>
      <TaskFileDetails
        v-if="expandedTaskId === task.task_id"
        :task-id="task.task_id"
        :items="fileDetails"
        :loading="fileDetailsLoading"
      />
      <div class="task-mobile-foot">
        <span class="task-mobile-time">{{ formatDateTime(task.created_at) }}</span>
        <div class="actions">
          <button
            v-if="isActive(task.status)"
            class="btn small"
            type="button"
            :disabled="busyId === task.task_id"
            @click="emit('cancel', task.task_id)"
          >
            <AppIcon name="close" :size="14" />
            {{ t('common.actions.cancel') }}
          </button>
          <button
            v-if="canRetry(task)"
            class="btn small"
            type="button"
            :disabled="busyId === task.task_id"
            @click="emit('retry', task.task_id)"
          >
            <AppIcon name="refresh" :size="14" />
            {{ t('common.actions.retry') }}
          </button>
          <button
            v-if="task.metadata_available"
            class="btn small"
            type="button"
            :disabled="busyId === task.task_id"
            @click="emit('metadata', task.task_id)"
          >
            <AppIcon name="file" :size="14" />
            {{ t('tasks.metadata') }}
          </button>
          <button
            v-if="!isActive(task.status)"
            class="btn small danger"
            type="button"
            :disabled="busyId === task.task_id"
            @click="emit('remove', task.task_id)"
          >
            <AppIcon name="trash" :size="14" />
            {{ t('common.actions.delete') }}
          </button>
        </div>
      </div>
    </article>
    <div v-if="tasks.length === 0" class="empty">
      <span class="empty-icon"><AppIcon name="inbox" :size="17" /></span>
      <strong>{{ emptyText || t('tasks.empty') }}</strong>
    </div>
  </div>
</div>
</template>

<style scoped>
.task-title-with-preview {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 8px;
}

.task-files-toggle {
  margin-top: 7px;
}
.task-file-details-cell {
  padding-top: 4px;
  padding-bottom: 4px;
  background: var(--surface-muted);
}
</style>
