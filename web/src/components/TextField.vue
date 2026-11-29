<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    modelValue: string
    label?: string
    secret?: boolean
    /** true = <input> nativo (teclado do aparelho); false = campo comandado pelo teclado na tela. */
    native?: boolean
    reveal?: boolean
    placeholder?: string
    focusId?: string
    autofocusField?: boolean
    autocomplete?: string
  }>(),
  {
    label: '',
    secret: false,
    native: false,
    reveal: false,
    placeholder: '',
    focusId: undefined,
    autofocusField: false,
    autocomplete: 'off',
  },
)

const emit = defineEmits<{
  (e: 'update:modelValue', v: string): void
  (e: 'focus'): void
  (e: 'submit'): void
  (e: 'activate'): void
}>()

const shown = computed(() => {
  if (props.secret && !props.reveal) return new Array(props.modelValue.length + 1).join('•')
  return props.modelValue
})

function onInput(e: Event): void {
  emit('update:modelValue', (e.target as HTMLInputElement).value)
}

// OK do controle remoto chega como click sintético (detail === 0) e leva ao teclado na tela;
// clique de mouse ou toque (detail > 0) só mantém o foco no campo, para o teclado físico funcionar.
function onClick(e: MouseEvent): void {
  if (e.detail === 0) emit('activate')
}

// Campo "de mentira" (TV): aceita também o teclado físico.
function onKey(e: KeyboardEvent): void {
  if (e.ctrlKey || e.metaKey || e.altKey) return
  if (e.key === 'Backspace') {
    // Só o teclado de computador manda "Backspace" em `key`; o Voltar de TV chega só por keyCode.
    e.preventDefault()
    e.stopPropagation()
    if (props.modelValue) emit('update:modelValue', props.modelValue.slice(0, -1))
    return
  }
  if (e.key && e.key.length === 1) {
    e.preventDefault()
    e.stopPropagation()
    emit('update:modelValue', props.modelValue + e.key)
  }
}
</script>

<template>
  <div class="field-wrap">
    <span v-if="label" class="field-label">{{ label }}</span>
    <input
      v-if="native"
      class="focusable field field-native"
      data-focusable
      :data-focus-id="focusId"
      :data-autofocus="autofocusField ? '' : undefined"
      :type="secret && !reveal ? 'password' : 'text'"
      :value="modelValue"
      :placeholder="placeholder"
      :autocomplete="autocomplete"
      :aria-label="label"
      autocapitalize="none"
      autocorrect="off"
      spellcheck="false"
      @input="onInput"
      @focus="emit('focus')"
      @keydown.enter="emit('submit')"
    />
    <div
      v-else
      class="focusable field field-tv"
      data-focusable
      tabindex="0"
      role="textbox"
      :aria-label="label"
      :data-focus-id="focusId"
      :data-autofocus="autofocusField ? '' : undefined"
      @focus="emit('focus')"
      @keydown="onKey"
      @click="onClick"
    >
      <span v-if="shown" class="field-text">{{ shown }}</span>
      <span v-else class="field-placeholder">{{ placeholder }}</span>
      <span class="field-caret"></span>
    </div>
  </div>
</template>
