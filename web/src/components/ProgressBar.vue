<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ value: number }>()
const pct = computed(() => {
  const v = props.value
  if (!isFinite(v) || v <= 0) return 0
  return v >= 1 ? 100 : Math.round(v * 1000) / 10
})
</script>

<template>
  <span class="pbar" role="progressbar" :aria-valuenow="Math.round(pct)" aria-valuemin="0" aria-valuemax="100">
    <span class="pbar-fill" :style="{ width: pct + '%' }"></span>
  </span>
</template>
