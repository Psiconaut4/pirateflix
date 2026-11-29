<script setup lang="ts">
import PfButton from './PfButton.vue'

defineProps<{ message: string }>()
const emit = defineEmits<{ (e: 'retry'): void }>()
</script>

<template>
  <div class="state-box">
    <p class="state-text">{{ message }}</p>
    <PfButton variant="primary" data-autofocus data-focus-id="retry" @click="emit('retry')">
      Tentar de novo
    </PfButton>
  </div>
</template>
