<script setup lang="ts">
import { ref } from 'vue'
import { useBackHandler, useTrap } from '../nav/vue'

const props = withDefaults(
  defineProps<{ title?: string; dismissable?: boolean; wide?: boolean }>(),
  { title: '', dismissable: true, wide: false },
)
const emit = defineEmits<{ (e: 'close'): void }>()

const panel = ref<HTMLElement | null>(null)

// Setas, OK e Voltar ficam presos ao modal enquanto ele existe.
useTrap(panel)
useBackHandler(() => {
  if (props.dismissable) emit('close')
  return true
})

function onOverlay(): void {
  if (props.dismissable) emit('close')
}
</script>

<template>
  <div class="modal-overlay" @click.self="onOverlay">
    <div
      ref="panel"
      class="modal-panel"
      :class="{ 'modal-wide': wide }"
      role="dialog"
      aria-modal="true"
      data-scroll-y
    >
      <h2 v-if="title" class="modal-title">{{ title }}</h2>
      <slot />
    </div>
  </div>
</template>
