<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import Modal from './Modal.vue'
import PfButton from './PfButton.vue'
import { data } from '../data'
import { errorMessage } from '../data/errors'
import { focusSelector } from '../nav/manager'
import { formatBytes } from '../util/format'
import type { Availability, MediaType, Version, VersionsResponse } from '../types'

const props = defineProps<{
  type: MediaType
  id: number
  season?: number
  episode?: number
}>()

// `picked`: a versão escolhida (ou null = voltar ao automático) e se a pessoa já confirmou um arquivo incomum.
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'picked', sourceId: string | null, confirmed: boolean): void
}>()

const loading = ref(true)
const error = ref('')
const resp = ref<VersionsResponse | null>(null)
const pending = ref<Version | null>(null)
const saving = ref(false)

const scopeNote = computed(() =>
  props.type === 'tv'
    ? 'Esta versão vale para a temporada inteira' +
      (props.season ? ' (temporada ' + props.season + ').' : '.')
    : 'Esta versão vale para este filme.',
)

const startId = computed<string>(() => {
  const r = resp.value
  if (!r || r.versions.length === 0) return ''
  if (r.chosen_id) return r.chosen_id
  const rec = r.versions.filter((v) => v.recommended)[0]
  return rec ? rec.id : r.versions[0].id
})

function audioText(v: Version): string {
  if (v.audio === 'pt-br') return 'Dublado'
  if (v.audio === 'en') return 'Inglês'
  if (v.audio === 'multi') return 'Multiáudio'
  return 'Áudio não identificado'
}

function availText(a: Availability): string {
  if (a === 'good') return 'Boa disponibilidade'
  if (a === 'medium') return 'Disponibilidade média'
  return 'Baixa disponibilidade'
}

function lineOf(v: Version): string {
  const parts: string[] = []
  if (v.quality) parts.push(v.quality)
  parts.push(audioText(v))
  const size = formatBytes(v.size_bytes)
  if (size) parts.push(size)
  return parts.join(' · ')
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    resp.value = await data.versions({
      type: props.type,
      id: props.id,
      season: props.season,
      episode: props.episode,
    })
  } catch (e) {
    error.value = errorMessage(e, 'Não foi possível procurar as versões agora.')
  } finally {
    loading.value = false
  }
  await nextTick()
  focusSelector('[data-autofocus]')
}

async function commit(v: Version, confirmed: boolean): Promise<void> {
  if (saving.value) return
  saving.value = true
  try {
    await data.setChosen({ type: props.type, id: props.id, season: props.season, source_id: v.id })
    emit('picked', v.id, confirmed)
    emit('close')
  } catch (e) {
    error.value = errorMessage(e, 'Não foi possível salvar a escolha.')
    pending.value = null
  } finally {
    saving.value = false
  }
}

function choose(v: Version): void {
  if (v.warning === 'unusual') pending.value = v
  else commit(v, false)
}

async function automatic(): Promise<void> {
  if (saving.value) return
  saving.value = true
  try {
    await data.clearChosen(props.type, props.id, props.season)
    emit('picked', null, false)
    emit('close')
  } catch (e) {
    error.value = errorMessage(e, 'Não foi possível voltar ao automático.')
  } finally {
    saving.value = false
  }
}

watch(pending, async () => {
  await nextTick()
  focusSelector('[data-autofocus]')
})

onMounted(load)
</script>

<template>
  <Modal title="Escolher versão" wide @close="emit('close')">
    <p class="modal-text">{{ scopeNote }}</p>

    <div v-if="loading" class="version-loading" role="status">
      <p class="state-text">Procurando versões…</p>
      <div class="skeleton skeleton-line"></div>
      <div class="skeleton skeleton-line"></div>
      <div class="skeleton skeleton-line"></div>
    </div>

    <template v-else-if="pending">
      <p class="modal-text">Este arquivo parece incomum. Usar mesmo assim?</p>
      <div class="modal-actions" data-nav-region="actions-confirm" data-nav-axis="h">
        <PfButton variant="primary" data-autofocus @click="commit(pending, true)">Usar mesmo assim</PfButton>
        <PfButton @click="pending = null">Cancelar</PfButton>
      </div>
    </template>

    <template v-else>
      <p v-if="error" class="form-error" role="alert">{{ error }}</p>
      <p v-if="resp && resp.versions.length === 0" class="state-text">
        Ainda não encontramos versões para este título.
      </p>
      <div v-if="resp && resp.versions.length > 0" class="version-list" data-nav-region="versions" data-nav-axis="v">
        <button
          v-for="v in resp.versions"
          :key="v.id"
          type="button"
          data-focusable
          class="focusable version-row"
          :class="{ 'is-current': v.id === resp.chosen_id }"
          :data-focus-id="'ver-' + v.id"
          :data-autofocus="v.id === startId ? '' : undefined"
          @click="choose(v)"
        >
          <span class="version-main">{{ lineOf(v) }}</span>
          <span class="version-sub">{{ availText(v.availability) }}</span>
          <span class="version-tags">
            <span v-if="v.recommended" class="tag tag-accent">Recomendada</span>
            <span v-if="v.audio_probable" class="tag">provável</span>
            <span v-if="v.warning === 'unusual'" class="tag tag-warn">Arquivo incomum</span>
            <span v-if="v.id === resp.chosen_id" class="tag tag-ok">Em uso</span>
          </span>
        </button>
      </div>
      <div class="modal-actions" data-nav-region="actions" data-nav-axis="h">
        <PfButton v-if="resp && resp.chosen_id" data-focus-id="ver-auto" @click="automatic">
          Voltar ao automático
        </PfButton>
        <span v-else-if="resp && resp.versions.length > 0" class="muted-note">Automático (em uso)</span>
        <PfButton data-focus-id="ver-close" :data-autofocus="resp && resp.versions.length === 0 ? '' : undefined" @click="emit('close')">
          Fechar
        </PfButton>
      </div>
    </template>
  </Modal>
</template>
