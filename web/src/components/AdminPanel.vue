<script setup lang="ts">
import { onMounted, ref } from 'vue'
import PfButton from './PfButton.vue'
import PromptModal from './PromptModal.vue'
import ConfirmModal from './ConfirmModal.vue'
import type { PromptField } from './promptTypes'
import { data } from '../data'
import { errorMessage } from '../data/errors'
import { session } from '../stores/session'
import { showToast } from '../stores/toast'
import { formatRelative } from '../util/format'
import type { AdminProfile, AdminSession } from '../types'

const profiles = ref<AdminProfile[]>([])
const sessions = ref<AdminSession[]>([])
const loading = ref(true)
const error = ref('')

const showCreate = ref(false)
const resetTarget = ref<AdminProfile | null>(null)
const deleteTarget = ref<AdminProfile | null>(null)
const revokeAllTarget = ref<AdminProfile | null>(null)
const formError = ref('')
const busy = ref(false)

const createFields: PromptField[] = [
  { key: 'username', label: 'Nome de usuário' },
  { key: 'password', label: 'Senha inicial', kind: 'secret' },
  { key: 'admin', label: 'Perfil administrador', kind: 'toggle' },
]
const resetFields: PromptField[] = [{ key: 'password', label: 'Nova senha', kind: 'secret' }]

function isMe(p: AdminProfile): boolean {
  return !!session.profile && String(session.profile.id) === String(p.id)
}

function devicesText(n: number): string {
  if (n === 0) return 'Nenhum aparelho conectado'
  return n === 1 ? '1 aparelho conectado' : n + ' aparelhos conectados'
}

async function load(): Promise<void> {
  error.value = ''
  try {
    const [p, s] = await Promise.all([data.adminProfiles(), data.adminSessions()])
    profiles.value = p
    sessions.value = s
  } catch (e) {
    error.value = errorMessage(e, 'Não foi possível carregar a administração.')
  } finally {
    loading.value = false
  }
}

function openCreate(): void {
  formError.value = ''
  showCreate.value = true
}

async function doCreate(v: { [key: string]: string }): Promise<void> {
  busy.value = true
  formError.value = ''
  try {
    await data.adminCreateProfile(v.username.trim(), v.password, v.admin === 'true')
    showCreate.value = false
    showToast('Perfil criado.')
    await load()
  } catch (e) {
    formError.value = errorMessage(e, 'Não foi possível criar o perfil.')
  } finally {
    busy.value = false
  }
}

function openReset(p: AdminProfile): void {
  formError.value = ''
  resetTarget.value = p
}

async function doReset(v: { [key: string]: string }): Promise<void> {
  const p = resetTarget.value
  if (!p) return
  busy.value = true
  formError.value = ''
  try {
    await data.adminResetPassword(p.id, v.password)
    resetTarget.value = null
    showToast('Senha redefinida. Os aparelhos desse perfil foram desconectados.')
    await load()
  } catch (e) {
    formError.value = errorMessage(e, 'Não foi possível redefinir a senha.')
  } finally {
    busy.value = false
  }
}

async function doDelete(): Promise<void> {
  const p = deleteTarget.value
  deleteTarget.value = null
  if (!p) return
  try {
    await data.adminDeleteProfile(p.id)
    showToast('Perfil removido.')
    await load()
  } catch (e) {
    showToast(errorMessage(e, 'Não foi possível remover o perfil.'))
  }
}

async function doRevokeAll(): Promise<void> {
  const p = revokeAllTarget.value
  revokeAllTarget.value = null
  if (!p) return
  try {
    await data.adminRevokeProfileSessions(p.id)
    showToast('Aparelhos desconectados.')
    await load()
  } catch (e) {
    showToast(errorMessage(e, 'Não foi possível desconectar os aparelhos.'))
  }
}

async function doRevoke(s: AdminSession): Promise<void> {
  try {
    await data.adminRevokeSession(s.id)
    showToast('Aparelho desconectado.')
    await load()
  } catch (e) {
    showToast(errorMessage(e, 'Não foi possível desconectar o aparelho.'))
  }
}

onMounted(load)
</script>

<template>
  <div class="admin">
    <p v-if="loading" class="state-text">Carregando…</p>
    <div v-else-if="error" class="state-box">
      <p class="state-text">{{ error }}</p>
      <PfButton data-focus-id="admin-retry" @click="load">Tentar de novo</PfButton>
    </div>

    <template v-else>
      <h3 class="setting-subtitle">Perfis</h3>
      <div v-for="p in profiles" :key="p.id" class="admin-row">
        <div class="admin-row-info">
          <span class="admin-name">{{ p.username }}</span>
          <span v-if="p.is_admin" class="tag tag-accent">Administrador</span>
          <span v-if="isMe(p)" class="tag">Você</span>
          <span class="muted">{{ devicesText(p.devices) }}</span>
        </div>
        <div class="admin-row-actions" :data-nav-region="'adm-p-' + p.id" data-nav-axis="h" data-scroll-x>
          <PfButton :data-focus-id="'adm-reset-' + p.id" @click="openReset(p)">Redefinir senha</PfButton>
          <PfButton v-if="p.devices > 0" :data-focus-id="'adm-revall-' + p.id" @click="revokeAllTarget = p">
            Derrubar todos os aparelhos
          </PfButton>
          <PfButton v-if="!isMe(p)" variant="danger" :data-focus-id="'adm-del-' + p.id" @click="deleteTarget = p">
            Remover
          </PfButton>
        </div>
      </div>
      <div class="admin-create" data-nav-region="adm-create" data-nav-axis="h">
        <PfButton variant="primary" data-focus-id="adm-create" @click="openCreate">Criar perfil</PfButton>
      </div>

      <h3 class="setting-subtitle">Aparelhos conectados</h3>
      <p v-if="sessions.length === 0" class="muted">Nenhum aparelho conectado.</p>
      <div v-for="s in sessions" :key="s.id" class="admin-row">
        <div class="admin-row-info">
          <span class="admin-name">{{ s.device_name }}</span>
          <span class="muted">Perfil {{ s.username }} · último uso {{ formatRelative(s.last_used_at) }}</span>
          <span v-if="s.current" class="tag tag-ok">Este aparelho</span>
        </div>
        <div v-if="!s.current" class="admin-row-actions" :data-nav-region="'adm-s-' + s.id" data-nav-axis="h">
          <PfButton :data-focus-id="'adm-rev-' + s.id" @click="doRevoke(s)">Derrubar</PfButton>
        </div>
      </div>
    </template>

    <PromptModal
      v-if="showCreate"
      title="Criar perfil"
      message="A pessoa entra com esse usuário e senha uma vez em cada aparelho."
      :fields="createFields"
      confirm-label="Criar perfil"
      :error="formError"
      :busy="busy"
      @submit="doCreate"
      @cancel="showCreate = false"
    />
    <PromptModal
      v-if="resetTarget"
      :title="'Redefinir senha de ' + resetTarget.username"
      message="Os aparelhos desse perfil serão desconectados."
      :fields="resetFields"
      confirm-label="Redefinir senha"
      :error="formError"
      :busy="busy"
      @submit="doReset"
      @cancel="resetTarget = null"
    />
    <ConfirmModal
      v-if="deleteTarget"
      title="Remover perfil"
      :message="'Remover o perfil ' + deleteTarget.username + '? A lista e o histórico dele serão apagados.'"
      confirm-label="Remover"
      danger
      @confirm="doDelete"
      @cancel="deleteTarget = null"
    />
    <ConfirmModal
      v-if="revokeAllTarget"
      title="Derrubar aparelhos"
      :message="'Desconectar todos os aparelhos do perfil ' + revokeAllTarget.username + '? Eles precisarão entrar de novo.'"
      confirm-label="Derrubar todos"
      danger
      @confirm="doRevokeAll"
      @cancel="revokeAllTarget = null"
    />
  </div>
</template>
