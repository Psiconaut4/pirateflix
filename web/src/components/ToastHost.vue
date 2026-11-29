<script setup lang="ts">
import { toasts } from '../stores/toast'
</script>

<template>
  <div class="toast-host" aria-live="polite">
    <div v-for="t in toasts.list" :key="t.id" class="toast">{{ t.text }}</div>
  </div>
</template>
