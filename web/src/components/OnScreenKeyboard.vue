<script setup lang="ts">
import { computed, ref } from 'vue'
import { LETTER_ROWS, SYMBOL_ROWS } from './osk'

const emit = defineEmits<{
  (e: 'key', ch: string): void
  (e: 'backspace'): void
  (e: 'clear'): void
  (e: 'done'): void
}>()

const shift = ref(false)
const symbols = ref(false)

const rows = computed(() => (symbols.value ? SYMBOL_ROWS : LETTER_ROWS))

function label(k: string): string {
  return shift.value ? k.toUpperCase() : k
}

function press(k: string): void {
  emit('key', shift.value ? k.toUpperCase() : k)
  // Maiúscula vale para uma letra só.
  if (shift.value) shift.value = false
}
</script>

<template>
  <div class="osk" data-nav-region="osk" data-nav-exit="up down right" aria-label="Teclado na tela">
    <div v-for="(row, ri) in rows" :key="(symbols ? 's' : 'l') + ri" class="osk-row">
      <button
        v-for="(k, ci) in row"
        :key="k + ci"
        type="button"
        data-focusable
        class="focusable osk-key"
        :data-focus-id="'osk-' + ri + '-' + ci"
        @click="press(k)"
      >
        {{ label(k) }}
      </button>
    </div>
    <div class="osk-row osk-actions">
      <button type="button" data-focusable class="focusable osk-key osk-wide" data-focus-id="osk-shift" :class="{ 'is-selected': shift }" @click="shift = !shift">
        {{ shift ? 'ABC' : 'abc' }}
      </button>
      <button type="button" data-focusable class="focusable osk-key osk-wide" data-focus-id="osk-sym" :class="{ 'is-selected': symbols }" @click="symbols = !symbols">
        {{ symbols ? 'abc' : '#+=' }}
      </button>
      <button type="button" data-focusable class="focusable osk-key osk-space" data-focus-id="osk-space" @click="emit('key', ' ')">
        Espaço
      </button>
      <button type="button" data-focusable class="focusable osk-key osk-wide" data-focus-id="osk-back" @click="emit('backspace')">
        Apagar
      </button>
      <button type="button" data-focusable class="focusable osk-key osk-wide" data-focus-id="osk-clear" @click="emit('clear')">
        Limpar
      </button>
      <button type="button" data-focusable class="focusable osk-key osk-wide osk-done" data-focus-id="osk-done" @click="emit('done')">
        Pronto
      </button>
    </div>
  </div>
</template>
