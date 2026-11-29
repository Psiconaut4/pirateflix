<script setup lang="ts">
import Modal from './Modal.vue'
import PfButton from './PfButton.vue'

withDefaults(
  defineProps<{
    title: string
    message: string
    confirmLabel?: string
    cancelLabel?: string
    danger?: boolean
  }>(),
  { confirmLabel: 'Confirmar', cancelLabel: 'Cancelar', danger: false },
)
const emit = defineEmits<{ (e: 'confirm'): void; (e: 'cancel'): void }>()
</script>

<template>
  <Modal :title="title" @close="emit('cancel')">
    <p class="modal-text">{{ message }}</p>
    <div class="modal-actions" data-nav-region="actions" data-nav-axis="h">
      <PfButton
        :variant="danger ? 'danger' : 'primary'"
        :data-autofocus="danger ? undefined : ''"
        @click="emit('confirm')"
      >
        {{ confirmLabel }}
      </PfButton>
      <PfButton :data-autofocus="danger ? '' : undefined" @click="emit('cancel')">
        {{ cancelLabel }}
      </PfButton>
    </div>
  </Modal>
</template>
