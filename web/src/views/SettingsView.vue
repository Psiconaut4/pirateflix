<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import PfButton from '../components/PfButton.vue'
import SettingsChoice from '../components/SettingsChoice.vue'
import AdminPanel from '../components/AdminPanel.vue'
import PromptModal from '../components/PromptModal.vue'
import ConfirmModal from '../components/ConfirmModal.vue'
import type { PromptField } from '../components/promptTypes'
import { data } from '../data'
import { errorMessage } from '../data/errors'
import { doLogout, savePrefs, session } from '../stores/session'
import { showToast } from '../stores/toast'
import { focusWhenReady } from '../nav/vue'
import type { AudioLang, Prefs, Quality, SubtitleSize, SystemStatus } from '../types'

const router = useRouter()

const prefs = computed<Prefs | null>(() => (session.profile ? session.profile.prefs : null))
const isAdmin = computed(() => !!session.profile && session.profile.is_admin)

const langOptions = [
  { value: 'pt-br', label: 'Português do Brasil' },
  { value: 'en', label: 'Inglês' },
]
const autoOptions = [
  { value: 'on', label: 'Ligada' },
  { value: 'off', label: 'Desligada' },
]
const sizeOptions = [
  { value: 'small', label: 'Pequena' },
  { value: 'medium', label: 'Média' },
  { value: 'large', label: 'Grande' },
]
const qualityOptions = [
  { value: 'auto', label: 'Automática' },
  { value: 'light', label: 'Mais leve' },
  { value: 'best', label: 'Melhor' },
]

async function setPref(patch: Partial<Prefs>): Promise<void> {
  try {
    await savePrefs(patch)
    showToast('Preferência salva.')
  } catch (e) {
    showToast(errorMessage(e, 'Não foi possível salvar agora.'))
  }
}
function onAudio(v: string): void {
  setPref({ audio_lang: v as AudioLang })
}
function onSubLang(v: string): void {
  setPref({ subtitle_lang: v as AudioLang })
}
function onAuto(v: string): void {
  setPref({ auto_subtitle: v === 'on' })
}
function onSize(v: string): void {
  setPref({ subtitle_size: v as SubtitleSize })
}
function onQuality(v: string): void {
  setPref({ quality: v as Quality })
}

// Conta
const showPassword = ref(false)
const passwordError = ref('')
const passwordBusy = ref(false)
const showClear = ref(false)
const showLogout = ref(false)

const passwordFields: PromptField[] = [
  { key: 'current', label: 'Senha atual', kind: 'secret' },
  { key: 'next', label: 'Nova senha', kind: 'secret' },
  { key: 'again', label: 'Repita a nova senha', kind: 'secret' },
]

function openPassword(): void {
  passwordError.value = ''
  showPassword.value = true
}

async function doPassword(v: { [key: string]: string }): Promise<void> {
  if (v.next !== v.again) {
    passwordError.value = 'As duas senhas novas não são iguais.'
    return
  }
  passwordBusy.value = true
  passwordError.value = ''
  try {
    await data.changePassword(v.current, v.next)
    showPassword.value = false
    showToast('Senha alterada. Os outros aparelhos foram desconectados.')
  } catch (e) {
    passwordError.value = errorMessage(e, 'Não foi possível trocar a senha.')
  } finally {
    passwordBusy.value = false
  }
}

async function doClear(): Promise<void> {
  showClear.value = false
  try {
    await data.clearHistory()
    showToast('Histórico limpo.')
  } catch (e) {
    showToast(errorMessage(e, 'Não foi possível limpar o histórico.'))
  }
}

async function doSignOut(): Promise<void> {
  showLogout.value = false
  await doLogout()
  await router.replace({ name: 'login' })
}

// Estado do sistema
const status = ref<SystemStatus | null>(null)
const statusLoading = ref(false)
const statusError = ref('')

function okText(v: string): string {
  return v === 'ok' ? 'funcionando' : 'fora do ar'
}

async function loadStatus(): Promise<void> {
  statusLoading.value = true
  statusError.value = ''
  try {
    status.value = await data.status()
  } catch (e) {
    status.value = null
    statusError.value = errorMessage(e, 'Não foi possível verificar agora.')
  } finally {
    statusLoading.value = false
  }
}

onMounted(() => {
  loadStatus()
  focusWhenReady()
})
</script>

<template>
  <main class="page page-settings">
    <h1 class="page-title">Configurações</h1>

    <section v-if="prefs" class="settings-section">
      <h2 class="section-title">Reprodução</h2>
      <SettingsChoice row-id="audio" label="Idioma do áudio" :options="langOptions" :model-value="prefs.audio_lang" @update:model-value="onAudio" />
      <SettingsChoice row-id="sublang" label="Idioma da legenda" :options="langOptions" :model-value="prefs.subtitle_lang" @update:model-value="onSubLang" />
      <SettingsChoice row-id="auto" label="Legenda automática" :options="autoOptions" :model-value="prefs.auto_subtitle ? 'on' : 'off'" @update:model-value="onAuto" />
      <SettingsChoice row-id="size" label="Tamanho da legenda" :options="sizeOptions" :model-value="prefs.subtitle_size" @update:model-value="onSize" />
      <SettingsChoice row-id="quality" label="Qualidade" :options="qualityOptions" :model-value="prefs.quality" @update:model-value="onQuality" />
    </section>

    <section class="settings-section">
      <h2 class="section-title">Conta</h2>
      <p v-if="session.profile" class="muted">Perfil: {{ session.profile.username }}</p>
      <div class="setting-buttons" data-nav-region="account" data-nav-axis="v">
        <PfButton data-focus-id="acc-password" @click="openPassword">Trocar senha</PfButton>
        <PfButton data-focus-id="acc-clear" @click="showClear = true">Limpar histórico de “Continuar assistindo”</PfButton>
        <PfButton variant="danger" data-focus-id="acc-logout" @click="showLogout = true">Sair deste aparelho</PfButton>
      </div>
    </section>

    <section v-if="isAdmin" class="settings-section">
      <h2 class="section-title">Administração</h2>
      <AdminPanel />
    </section>

    <section class="settings-section">
      <h2 class="section-title">Sobre</h2>
      <p class="muted">Pirateflix</p>
      <p v-if="statusLoading" class="state-text">Verificando o sistema…</p>
      <p v-else-if="statusError" class="state-text">{{ statusError }}</p>
      <ul v-else-if="status" class="status-list">
        <li>Busca de fontes: <strong :class="status.search === 'ok' ? 'text-ok' : 'text-bad'">{{ okText(status.search) }}</strong></li>
        <li>Reprodução de vídeo: <strong :class="status.streaming === 'ok' ? 'text-ok' : 'text-bad'">{{ okText(status.streaming) }}</strong></li>
        <li>Banco de dados: <strong :class="status.database === 'ok' ? 'text-ok' : 'text-bad'">{{ okText(status.database) }}</strong></li>
      </ul>
      <div class="setting-buttons" data-nav-region="about" data-nav-axis="h">
        <PfButton data-focus-id="about-refresh" :disabled="statusLoading" @click="loadStatus">Verificar de novo</PfButton>
      </div>
      <!--
        TODO(antes de publicar): conferir nos termos vigentes do TMDB o texto e o logo
        exigidos para a atribuição. O texto abaixo é provisório e não inclui o logo.
      -->
      <p class="attribution">
        Este produto usa a API do TMDB, mas não é endossado nem certificado pelo TMDB.
      </p>
    </section>

    <PromptModal
      v-if="showPassword"
      title="Trocar senha"
      message="Os outros aparelhos deste perfil serão desconectados."
      :fields="passwordFields"
      confirm-label="Trocar senha"
      :error="passwordError"
      :busy="passwordBusy"
      @submit="doPassword"
      @cancel="showPassword = false"
    />
    <ConfirmModal
      v-if="showClear"
      title="Limpar histórico"
      message="Os títulos sairão de “Continuar assistindo” e o progresso será apagado. Quer continuar?"
      confirm-label="Limpar"
      danger
      @confirm="doClear"
      @cancel="showClear = false"
    />
    <ConfirmModal
      v-if="showLogout"
      title="Sair deste aparelho"
      message="Você precisará entrar de novo com usuário e senha neste aparelho."
      confirm-label="Sair"
      danger
      @confirm="doSignOut"
      @cancel="showLogout = false"
    />
  </main>
</template>
