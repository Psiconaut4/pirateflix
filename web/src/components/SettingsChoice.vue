<script setup lang="ts">
import PfButton from './PfButton.vue'

defineProps<{
  label: string
  options: Array<{ value: string; label: string }>
  modelValue: string
  rowId: string
}>()

const emit = defineEmits<{ (e: 'update:modelValue', v: string): void }>()
</script>

<template>
  <div class="setting-row">
    <span class="setting-label">{{ label }}</span>
    <div class="setting-choices" data-scroll-x :data-nav-region="'set-' + rowId" data-nav-axis="h">
      <PfButton
        v-for="o in options"
        :key="o.value"
        variant="chip"
        :selected="modelValue === o.value"
        :data-focus-id="'set-' + rowId + '-' + o.value"
        @click="emit('update:modelValue', o.value)"
      >
        {{ o.label }}
      </PfButton>
    </div>
  </div>
</template>
