<script setup lang="ts">
import type { Item } from '../types'
import TmdbImage from './TmdbImage.vue'
import ProgressBar from './ProgressBar.vue'

defineProps<{ item: Item; progress?: number; caption?: string; focusId: string }>()
</script>

<template>
  <button
    type="button"
    data-focusable
    class="focusable poster-card"
    :data-focus-id="focusId"
    :aria-label="item.title"
  >
    <span class="poster-frame ratio-2-3">
      <TmdbImage :path="item.poster" size="w342" />
      <span v-if="!item.poster" class="poster-fallback">{{ item.title }}</span>
      <ProgressBar v-if="progress !== undefined && progress > 0" :value="progress" class="poster-progress" />
    </span>
    <span v-if="caption" class="poster-caption">{{ caption }}</span>
  </button>
</template>
