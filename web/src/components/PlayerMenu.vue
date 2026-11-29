<script setup lang="ts">
import Modal from './Modal.vue'
import PfButton from './PfButton.vue'
import Icon from './Icon.vue'
import { formatOffset } from '../util/format'
import type { SubtitleSize, SubtitleTrack } from '../types'

defineProps<{
  tracks: SubtitleTrack[]
  activeId: string | null
  audioLabel: string
  offsetMs: number
  size: SubtitleSize
  preparingId: string
}>()

const emit = defineEmits<{
  (e: 'select', id: string | null): void
  (e: 'offset', deltaMs: number): void
  (e: 'reset-offset'): void
  (e: 'size', size: SubtitleSize): void
  (e: 'close'): void
}>()

const sizes: Array<{ value: SubtitleSize; label: string }> = [
  { value: 'small', label: 'Pequena' },
  { value: 'medium', label: 'Média' },
  { value: 'large', label: 'Grande' },
]

function hint(t: SubtitleTrack, preparingId: string): string {
  if (t.ready) return ''
  if (preparingId === t.id || t.progress_pct > 0) return 'Preparando legenda… ' + t.progress_pct + '%'
  return 'Precisa ser preparada (pode levar um tempo)'
}
</script>

<template>
  <Modal title="Áudio e legendas" @close="emit('close')">
    <p class="menu-section">Áudio</p>
    <p class="modal-text">{{ audioLabel || 'Padrão do arquivo' }}</p>
    <p class="muted-note">Para trocar o áudio, escolha outra versão do título.</p>

    <p class="menu-section">Legendas</p>
    <div class="menu-list" data-nav-region="subs" data-nav-axis="v">
      <button
        type="button"
        data-focusable
        class="focusable menu-row"
        :class="{ 'is-current': activeId === null }"
        data-focus-id="sub-none"
        :data-autofocus="activeId === null ? '' : undefined"
        @click="emit('select', null)"
      >
        <span class="menu-row-main">Nenhuma</span>
        <Icon v-if="activeId === null" name="check" />
      </button>
      <button
        v-for="t in tracks"
        :key="t.id"
        type="button"
        data-focusable
        class="focusable menu-row"
        :class="{ 'is-current': activeId === t.id }"
        :data-focus-id="'sub-' + t.id"
        :data-autofocus="activeId === t.id ? '' : undefined"
        @click="emit('select', t.id)"
      >
        <span class="menu-row-main">{{ t.label }}</span>
        <span v-if="hint(t, preparingId)" class="menu-row-hint">{{ hint(t, preparingId) }}</span>
        <Icon v-if="activeId === t.id" name="check" />
      </button>
    </div>

    <p class="menu-section">Sincronia da legenda</p>
    <div class="menu-stepper" data-nav-region="sync" data-nav-axis="h">
      <PfButton data-focus-id="sync-minus" :disabled="activeId === null" @click="emit('offset', -250)">&minus;</PfButton>
      <span class="menu-stepper-value">{{ formatOffset(offsetMs) }}</span>
      <PfButton data-focus-id="sync-plus" :disabled="activeId === null" @click="emit('offset', 250)">+</PfButton>
      <PfButton variant="chip" data-focus-id="sync-reset" :disabled="activeId === null || offsetMs === 0" @click="emit('reset-offset')">
        Zerar
      </PfButton>
    </div>
    <p class="muted-note">Use − se a legenda aparece depois da fala e + se aparece antes.</p>

    <p class="menu-section">Tamanho da legenda</p>
    <div class="menu-sizes" data-nav-region="sizes" data-nav-axis="h">
      <PfButton
        v-for="s in sizes"
        :key="s.value"
        variant="chip"
        :selected="size === s.value"
        :data-focus-id="'size-' + s.value"
        @click="emit('size', s.value)"
      >
        {{ s.label }}
      </PfButton>
    </div>

    <div class="modal-actions" data-nav-region="actions" data-nav-axis="h">
      <PfButton variant="primary" data-focus-id="menu-close" @click="emit('close')">Fechar</PfButton>
    </div>
  </Modal>
</template>
