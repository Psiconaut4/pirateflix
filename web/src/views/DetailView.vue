<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PfButton from '../components/PfButton.vue'
import Icon from '../components/Icon.vue'
import TmdbImage from '../components/TmdbImage.vue'
import ProgressBar from '../components/ProgressBar.vue'
import LoadError from '../components/LoadError.vue'
import VersionPicker from '../components/VersionPicker.vue'
import { data } from '../data'
import { errorMessage } from '../data/errors'
import { showToast } from '../stores/toast'
import { focusWhenReady } from '../nav/vue'
import { backdropSize } from '../util/images'
import { pickResume, seasonsFromSummary } from '../util/episodes'
import type { ResumePick } from '../util/episodes'
import {
  formatDurationMin,
  formatRating,
  formatSeasonEpisode,
  formatTime,
  fraction,
} from '../util/format'
import type { Item, ItemDetail, MediaType, ProgressEntry, SeasonDetail } from '../types'

const route = useRoute()
const router = useRouter()

const type = computed(() => route.params.type as MediaType)
const id = computed(() => Number(route.params.id))

const detail = ref<ItemDetail | null>(null)
const entries = ref<ProgressEntry[]>([])
const inList = ref(false)
const loading = ref(true)
const error = ref('')

const resume = ref<ResumePick | null>(null)
const selectedSeason = ref(1)
const seasonCache = reactive<{ [n: number]: SeasonDetail }>({})
const seasonLoading = ref(false)
const seasonError = ref('')
const showPicker = ref(false)
const bdSize = backdropSize()

const seasonList = computed(() => (detail.value && detail.value.seasons ? detail.value.seasons : []))
const currentSeason = computed<SeasonDetail | null>(() => seasonCache[selectedSeason.value] || null)

const progressMap = computed(() => {
  const map: { [key: string]: ProgressEntry } = {}
  for (let i = 0; i < entries.value.length; i++) {
    const e = entries.value[i]
    map[e.season + ':' + e.episode] = e
  }
  return map
})

const playLabel = computed(() => {
  if (type.value === 'movie') {
    const e = entries.value.filter((x) => !x.completed && x.position_sec > 0)[0]
    return e ? 'Continuar de ' + formatTime(e.position_sec) : 'Assistir'
  }
  const r = resume.value
  if (!r) return 'Assistir'
  return (r.inProgress ? 'Continuar ' : 'Assistir ') + formatSeasonEpisode(r.season, r.episode)
})

const meta = computed(() => {
  const d = detail.value
  if (!d) return [] as string[]
  const out: string[] = []
  if (d.year) out.push(String(d.year))
  const dur = formatDurationMin(d.runtime_min)
  if (dur) out.push(type.value === 'tv' ? dur + ' por episódio' : dur)
  out.push(type.value === 'tv' ? 'Série' : 'Filme')
  return out
})

const castLine = computed(() => {
  const d = detail.value
  if (!d || d.cast.length === 0) return ''
  return d.cast
    .slice(0, 6)
    .map((c) => c.name)
    .join(', ')
})

/** Episódio usado ao consultar as versões: o da retomada (se for desta temporada) ou o primeiro. */
const versionEpisode = computed<number>(() => {
  const r = resume.value
  if (r && r.season === selectedSeason.value) return r.episode
  const s = currentSeason.value
  return s && s.episodes.length > 0 ? s.episodes[0].number : 1
})

async function loadSeason(n: number): Promise<void> {
  if (seasonCache[n]) return
  seasonLoading.value = true
  seasonError.value = ''
  try {
    seasonCache[n] = await data.season(id.value, n)
  } catch (e) {
    seasonError.value = errorMessage(e, 'Não foi possível carregar os episódios.')
  } finally {
    seasonLoading.value = false
  }
}

async function selectSeason(n: number): Promise<void> {
  selectedSeason.value = n
  await loadSeason(n)
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  let prefer = '[data-focus-id="btn-play"]'
  try {
    const d = await data.detail(type.value, id.value)
    const [ent, lst] = await Promise.all([
      data.titleProgress(type.value, id.value).catch(() => [] as ProgressEntry[]),
      data.getList().catch(() => [] as Item[]),
    ])
    detail.value = d
    entries.value = ent
    inList.value = lst.some((x) => x.id === id.value && x.type === type.value)
    if (type.value === 'tv') {
      const eps = seasonsFromSummary(d.seasons || [])
      resume.value = pickResume(eps, ent)
      selectedSeason.value = resume.value ? resume.value.season : eps.length > 0 ? eps[0].number : 1
      await loadSeason(selectedSeason.value)
      if (resume.value) {
        prefer = '[data-focus-id="ep-' + resume.value.season + '-' + resume.value.episode + '"]'
      }
    }
  } catch (e) {
    error.value = errorMessage(e, 'Não foi possível carregar este título.')
  } finally {
    loading.value = false
  }
  focusWhenReady(prefer)
}

function goWatch(season?: number, episode?: number): void {
  const query: { [key: string]: string } = {}
  if (type.value === 'tv') {
    query.season = String(season || 1)
    query.episode = String(episode || 1)
  }
  router.push({ name: 'watch', params: { type: type.value, id: String(id.value) }, query })
}

function playMain(): void {
  if (type.value === 'tv' && resume.value) goWatch(resume.value.season, resume.value.episode)
  else goWatch()
}

async function toggleList(): Promise<void> {
  try {
    if (inList.value) {
      await data.removeFromList(type.value, id.value)
      inList.value = false
      showToast('Removido da Minha lista.')
    } else {
      await data.addToList(type.value, id.value)
      inList.value = true
      showToast('Adicionado à Minha lista.')
    }
  } catch (e) {
    showToast(errorMessage(e))
  }
}

function onPicked(sourceId: string | null): void {
  showToast(sourceId ? 'Versão salva.' : 'Voltamos ao modo automático.')
}

function episodeFraction(season: number, episode: number): number {
  const e = progressMap.value[season + ':' + episode]
  return e ? fraction(e.position_sec, e.duration_sec) : 0
}

function episodeDone(season: number, episode: number): boolean {
  const e = progressMap.value[season + ':' + episode]
  return !!e && e.completed
}

onMounted(load)
</script>

<template>
  <main class="page page-detail">
    <div v-if="loading" class="detail-skeleton" aria-busy="true">
      <div class="skeleton skeleton-title"></div>
      <div class="skeleton skeleton-line"></div>
      <div class="skeleton skeleton-line"></div>
    </div>

    <LoadError v-else-if="error" :message="error" @retry="load" />

    <template v-else-if="detail">
      <section class="detail-hero" data-scroll-top>
        <div class="detail-bg">
          <TmdbImage :path="detail.backdrop" :size="bdSize" />
        </div>
        <div class="detail-shade"></div>
        <div class="detail-content">
          <div class="detail-poster-col">
            <div class="ratio-2-3 detail-poster">
              <TmdbImage :path="detail.poster" size="w342" />
            </div>
          </div>
          <div class="detail-info">
            <h1 class="detail-title">{{ detail.title }}</h1>
            <p class="detail-meta">
              <span v-for="m in meta" :key="m">{{ m }}</span>
              <span v-if="formatRating(detail.rating)" class="hero-rating">&#9733; {{ formatRating(detail.rating) }}</span>
            </p>
            <p v-if="detail.genres.length > 0" class="detail-genres">{{ detail.genres.join(' · ') }}</p>
            <p class="detail-overview">{{ detail.overview }}</p>
            <div class="detail-actions" data-nav-region="actions" data-nav-axis="h">
              <PfButton variant="primary" data-focus-id="btn-play" @click="playMain">
                <Icon name="play" />
                <span>{{ playLabel }}</span>
              </PfButton>
              <PfButton data-focus-id="btn-list" @click="toggleList">
                <Icon :name="inList ? 'check' : 'add'" />
                <span>{{ inList ? 'Na minha lista' : 'Minha lista' }}</span>
              </PfButton>
              <PfButton data-focus-id="btn-version" @click="showPicker = true">
                <Icon name="settings" />
                <span>Escolher versão</span>
              </PfButton>
            </div>
            <p v-if="castLine" class="detail-cast"><span class="muted">Elenco:</span> {{ castLine }}</p>
          </div>
        </div>
      </section>

      <section v-if="type === 'tv'" class="detail-seasons">
        <div
          class="season-chips"
          data-scroll-x
          data-nav-region="seasons"
          data-nav-axis="h"
          data-nav-remember
        >
          <PfButton
            v-for="s in seasonList"
            :key="s.number"
            variant="chip"
            :selected="s.number === selectedSeason"
            :data-focus-id="'season-' + s.number"
            @click="selectSeason(s.number)"
          >
            Temporada {{ s.number }}
          </PfButton>
        </div>

        <div v-if="seasonLoading" class="episode-list" aria-busy="true">
          <div v-for="n in 4" :key="n" class="skeleton episode-skeleton"></div>
        </div>
        <div v-else-if="seasonError" class="state-box">
          <p class="state-text">{{ seasonError }}</p>
          <PfButton data-focus-id="season-retry" @click="loadSeason(selectedSeason)">Tentar de novo</PfButton>
        </div>
        <div
          v-else-if="currentSeason"
          class="episode-list"
          data-nav-region="episodes"
          data-nav-axis="v"
          data-nav-remember
        >
          <button
            v-for="ep in currentSeason.episodes"
            :key="ep.number"
            type="button"
            data-focusable
            class="focusable episode"
            :data-focus-id="'ep-' + selectedSeason + '-' + ep.number"
            @click="goWatch(selectedSeason, ep.number)"
          >
            <span class="ep-thumb-col">
              <span class="ratio-16-9 ep-thumb">
                <TmdbImage :path="ep.still" size="w185" />
                <ProgressBar
                  v-if="episodeFraction(selectedSeason, ep.number) > 0 && !episodeDone(selectedSeason, ep.number)"
                  :value="episodeFraction(selectedSeason, ep.number)"
                  class="poster-progress"
                />
              </span>
            </span>
            <span class="ep-info">
              <span class="ep-head">
                <span class="ep-num">{{ ep.number }}</span>
                <span class="ep-name">{{ ep.name }}</span>
                <span v-if="episodeDone(selectedSeason, ep.number)" class="tag tag-ok">Assistido</span>
              </span>
              <span v-if="formatDurationMin(ep.runtime_min)" class="ep-meta">{{ formatDurationMin(ep.runtime_min) }}</span>
              <span v-if="ep.overview" class="ep-overview">{{ ep.overview }}</span>
            </span>
          </button>
        </div>
      </section>
    </template>

    <VersionPicker
      v-if="showPicker && detail"
      :type="type"
      :id="id"
      :season="type === 'tv' ? selectedSeason : undefined"
      :episode="type === 'tv' ? versionEpisode : undefined"
      @close="showPicker = false"
      @picked="onPicked"
    />
  </main>
</template>
