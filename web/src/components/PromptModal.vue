<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import Modal from './Modal.vue'
import PfButton from './PfButton.vue'
import TextField from './TextField.vue'
import OnScreenKeyboard from './OnScreenKeyboard.vue'
import type { PromptField } from './promptTypes'
import { useNativeKeyboard } from '../util/device'
import { focusSelector } from '../nav/manager'

const props = withDefaults(
  defineProps<{
    title: string
    fields: PromptField[]
    confirmLabel?: string
    message?: string
    error?: string
    busy?: boolean
  }>(),
  { confirmLabel: 'Salvar', message: '', error: '', busy: false },
)

const emit = defineEmits<{
  (e: 'submit', values: { [key: string]: string }): void
  (e: 'cancel'): void
}>()

const native = useNativeKeyboard()
const values = reactive<{ [key: string]: string }>({})
for (let i = 0; i < props.fields.length; i++) {
  values[props.fields[i].key] = props.fields[i].kind === 'toggle' ? 'false' : ''
}
const active = ref<string>(props.fields.length > 0 ? props.fields[0].key : '')
const reveal = ref(false)

const hasSecret = computed(() => props.fields.some((f) => f.kind === 'secret'))
const valid = computed(() =>
  props.fields.every((f) => f.kind === 'toggle' || (values[f.key] || '').trim() !== ''),
)

function typeChar(ch: string): void {
  if (active.value) values[active.value] = (values[active.value] || '') + ch
}
function backspace(): void {
  if (active.value) values[active.value] = (values[active.value] || '').slice(0, -1)
}
function clearActive(): void {
  if (active.value) values[active.value] = ''
}
function focusField(key: string): void {
  focusSelector('[data-focus-id="pf-' + key + '"]')
}
function onDone(): void {
  const idx = props.fields.findIndex((f) => f.key === active.value)
  for (let i = idx + 1; i < props.fields.length; i++) {
    if (props.fields[i].kind !== 'toggle') {
      focusField(props.fields[i].key)
      return
    }
  }
  focusSelector('[data-focus-id="prompt-confirm"]')
}
function toggle(key: string): void {
  values[key] = values[key] === 'true' ? 'false' : 'true'
}
function submit(): void {
  if (!valid.value || props.busy) return
  const out: { [key: string]: string } = {}
  Object.keys(values).forEach((k) => {
    out[k] = values[k]
  })
  emit('submit', out)
}
function goKeyboard(): void {
  focusSelector('[data-focus-id="osk-0-0"]')
}
</script>

<template>
  <Modal :title="title" :wide="!native" @close="emit('cancel')">
    <p v-if="message" class="modal-text">{{ message }}</p>
    <div v-for="(f, i) in fields" :key="f.key" class="prompt-field">
      <PfButton
        v-if="f.kind === 'toggle'"
        :selected="values[f.key] === 'true'"
        :data-focus-id="'pf-' + f.key"
        @click="toggle(f.key)"
      >
        {{ f.label }}: {{ values[f.key] === 'true' ? 'Sim' : 'Não' }}
      </PfButton>
      <TextField
        v-else
        v-model="values[f.key]"
        :label="f.label"
        :secret="f.kind === 'secret'"
        :native="native"
        :reveal="reveal"
        :focus-id="'pf-' + f.key"
        :autofocus-field="i === 0"
        @focus="active = f.key"
        @submit="submit"
        @activate="goKeyboard"
      />
    </div>
    <div v-if="hasSecret" class="prompt-field">
      <PfButton variant="chip" :selected="reveal" data-focus-id="prompt-reveal" @click="reveal = !reveal">
        {{ reveal ? 'Ocultar senha' : 'Mostrar senha' }}
      </PfButton>
    </div>
    <OnScreenKeyboard
      v-if="!native"
      @key="typeChar"
      @backspace="backspace"
      @clear="clearActive"
      @done="onDone"
    />
    <p v-if="error" class="form-error" role="alert">{{ error }}</p>
    <div class="modal-actions" data-nav-region="actions" data-nav-axis="h">
      <PfButton variant="primary" :disabled="busy || !valid" data-focus-id="prompt-confirm" @click="submit">
        {{ busy ? 'Aguarde…' : confirmLabel }}
      </PfButton>
      <PfButton data-focus-id="prompt-cancel" @click="emit('cancel')">Cancelar</PfButton>
    </div>
  </Modal>
</template>
