<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ taskId: string; index: number }>()
const src = computed(() => `/api/v1/tasks/${encodeURIComponent(props.taskId)}/files/${props.index}/thumbnail`)
const loaded = ref(false)
const unavailable = ref(false)

watch(src, () => {
  loaded.value = false
  unavailable.value = false
})
</script>

<template>
  <span class="task-video-thumbnail" aria-hidden="true">
    <AppIcon v-if="!loaded" name="play" :size="15" />
    <img
      v-if="!unavailable"
      :key="src"
      :src="src"
      :class="{ loaded }"
      alt=""
      width="52"
      height="32"
      loading="lazy"
      decoding="async"
      @load="loaded = true"
      @error="unavailable = true"
    />
  </span>
</template>

<style scoped>
.task-video-thumbnail {
  position: relative;
  display: inline-grid;
  flex: none;
  place-items: center;
  width: 52px;
  height: 32px;
  overflow: hidden;
  color: var(--text-3);
  background: var(--surface-muted);
  border: 1px solid var(--line);
  border-radius: 6px;
}

.task-video-thumbnail img {
  position: absolute;
  width: 100%;
  height: 100%;
  object-fit: cover;
  opacity: 0;
}

.task-video-thumbnail img.loaded {
  opacity: 1;
}
</style>
