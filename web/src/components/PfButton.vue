<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    variant?: 'primary' | 'secondary' | 'ghost' | 'chip' | 'danger'
    selected?: boolean
    block?: boolean
    disabled?: boolean
  }>(),
  { variant: 'secondary', selected: false, block: false, disabled: false },
)

const cls = computed(() => {
  const list = ['btn', 'focusable', 'btn-' + props.variant]
  if (props.selected) list.push('is-selected')
  if (props.block) list.push('btn-block')
  return list
})
</script>

<template>
  <button type="button" data-focusable :class="cls" :disabled="disabled">
    <slot />
  </button>
</template>
