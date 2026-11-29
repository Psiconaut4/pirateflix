<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PfButton from '../components/PfButton.vue'
import TextField from '../components/TextField.vue'
import OnScreenKeyboard from '../components/OnScreenKeyboard.vue'
import { IS_MOCK } from '../data'
import { HttpError, errorMessage } from '../data/errors'
import { MOCK_PASSWORD, MOCK_USER } from '../data/mock'
import { doLogin } from '../stores/session'
import { useNativeKeyboard } from '../util/device'
import { focusSelector } from '../nav/manager'
import { focusWhenReady } from '../nav/vue'

const route = useRoute()
const router = useRouter()

const native = useNativeKeyboard()
const username = ref('')
const password = ref('')
const reveal = ref(false)
const active = ref<'u' | 'p'>('u')
const error = ref('')
const busy = ref(false)

function typeChar(ch: string): void {
  if (active.value === 'u') username.value += ch
  else password.value += ch
}
function backspace(): void {
  if (active.value === 'u') username.value = username.value.slice(0, -1)
  else password.value = password.value.slice(0, -1)
}
function clearActive(): void {
  if (active.value === 'u') username.value = ''
  else password.value = ''
}
function onDone(): void {
  if (active.value === 'u') focusSelector('[data-focus-id="login-pass"]')
  else focusSelector('[data-focus-id="login-submit"]')
}
function goKeyboard(): void {
  focusSelector('[data-focus-id="osk-0-0"]')
}

function nextPath(): string {
  const n = route.query.next
  const s = Array.isArray(n) ? n[0] : n
  if (typeof s === 'string' && s.charAt(0) === '/' && s.charAt(1) !== '/') return s
  return '/'
}

async function submit(): Promise<void> {
  if (busy.value) return
  if (!username.value.trim() || !password.value) {
    error.value = 'Informe o usuário e a senha.'
    return
  }
  busy.value = true
  error.value = ''
  try {
    await doLogin(username.value.trim(), password.value)
    await router.replace(nextPath())
  } catch (e) {
    if (e instanceof HttpError && e.code === 'too_many_attempts') {
      error.value =
        e.retryAfterSec !== null
          ? 'Muitas tentativas. Tente de novo em ' + e.retryAfterSec + ' segundos.'
          : 'Muitas tentativas. Tente de novo em instantes.'
    } else if (e instanceof HttpError && e.code === 'invalid_credentials') {
      error.value = 'Usuário ou senha incorretos.'
    } else {
      error.value = errorMessage(e, 'Não foi possível entrar agora. Tente de novo.')
    }
  } finally {
    busy.value = false
  }
}

onMounted(() => {
  focusWhenReady('[data-autofocus]')
})
</script>

<template>
  <main class="login">
    <div class="login-box">
      <h1 class="brand brand-xl">Pirateflix</h1>
      <p class="login-sub">Entre com o seu perfil. Você só precisa fazer isso uma vez neste aparelho.</p>
      <p v-if="IS_MOCK" class="muted-note">
        Modo de demonstração: usuário “{{ MOCK_USER }}” e senha “{{ MOCK_PASSWORD }}”.
      </p>

      <div class="login-fields">
        <TextField
          v-model="username"
          label="Usuário"
          placeholder="Seu usuário"
          :native="native"
          focus-id="login-user"
          autocomplete="username"
          autofocus-field
          @focus="active = 'u'"
          @submit="submit"
          @activate="goKeyboard"
        />
        <TextField
          v-model="password"
          label="Senha"
          placeholder="Sua senha"
          secret
          :native="native"
          :reveal="reveal"
          focus-id="login-pass"
          autocomplete="current-password"
          @focus="active = 'p'"
          @submit="submit"
          @activate="goKeyboard"
        />
      </div>

      <OnScreenKeyboard
        v-if="!native"
        @key="typeChar"
        @backspace="backspace"
        @clear="clearActive"
        @done="onDone"
      />

      <p v-if="error" class="form-error" role="alert">{{ error }}</p>

      <div class="login-actions" data-nav-region="login-actions" data-nav-axis="h">
        <PfButton variant="primary" :disabled="busy" data-focus-id="login-submit" @click="submit">
          {{ busy ? 'Entrando…' : 'Entrar' }}
        </PfButton>
        <PfButton variant="chip" :selected="reveal" data-focus-id="login-reveal" @click="reveal = !reveal">
          {{ reveal ? 'Ocultar senha' : 'Mostrar senha' }}
        </PfButton>
      </div>
    </div>
  </main>
</template>
