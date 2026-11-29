<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import ContentRow from '../components/ContentRow.vue'
import PosterCard from '../components/PosterCard.vue'
import PfButton from '../components/PfButton.vue'
import Icon from '../components/Icon.vue'
import TmdbImage from '../components/TmdbImage.vue'
import LoadError from '../components/LoadError.vue'
import { data } from '../data'
import { errorMessage } from '../data/errors'
import { showToast } from '../stores/toast'
import { focusWhenReady } from '../nav/vue'
import { backdropSize } from '../util/images'
import { formatSeasonEpisode, formatRating, fraction } from '../util/format'
import type { ContinueEntry, Home, Item } from '../types'

const router = useRouter()

const home = ref<Home | null>(null)
const cont = ref<ContinueEntry[]>([])
const list = ref<Item[]>([])
const loading = ref(true)
const error = ref('')

const hero = computed(() => (home.value ? home.value.hero : null))
const heroInList = computed(() => {
  const h = hero.value
  return h !== null && list.value.some((x) => x.id === h.id && x.type === h.type)
})
const heroContinue = computed(() => {
  const h = hero.value
  if (!h) return null
  const found = cont.value.filter((c) => c.item.id === h.id && c.item.type === h.type)[0]
  return found || null
})
const bdSize = backdropSize()

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const [h, c, l] = await Promise.all([
      data.home(),
      data.continueWatching().catch(() => [] as ContinueEntry[]),
      data.getList().catch(() => [] as Item[]),
    ])
    home.value = h
    cont.value = c
    list.value = l
  } catch (e) {
    error.value = errorMessage(e, 'Não foi possível carregar o catálogo agora.')
  } finally {
    loading.value = false
  }
  focusWhenReady('[data-focus-id="hero-play"]')
}

function openDetail(it: Item): void {
  router.push({ name: 'detail', params: { type: it.type, id: String(it.id) } })
}

function playItem(it: Item, season?: number, episode?: number): void {
  const query: { [key: string]: string } = {}
  if (it.type === 'tv') {
    query.season = String(season || 1)
    query.episode = String(episode || 1)
  }
  router.push({ name: 'watch', params: { type: it.type, id: String(it.id) }, query })
}

function playHero(): void {
  const h = hero.value
  if (!h) return
  const c = heroContinue.value
  if (c) playItem(h, c.season, c.episode)
  else playItem(h)
}

function playContinue(c: ContinueEntry): void {
  playItem(c.item, c.season, c.episode)
}

async function toggleHeroList(): Promise<void> {
  const h = hero.value
  if (!h) return
  try {
    if (heroInList.value) {
      await data.removeFromList(h.type, h.id)
      list.value = list.value.filter((x) => !(x.id === h.id && x.type === h.type))
      showToast('Removido da Minha lista.')
    } else {
      await data.addToList(h.type, h.id)
      list.value = [h].concat(list.value)
      showToast('Adicionado à Minha lista.')
    }
  } catch (e) {
    showToast(errorMessage(e))
  }
}

function contCaption(c: ContinueEntry): string {
  if (c.item.type === 'tv' && c.season !== undefined && c.episode !== undefined) {
    return formatSeasonEpisode(c.season, c.episode)
  }
  return ''
}

onMounted(load)
</script>

<template>
  <main class="page page-home">
    <div v-if="loading" class="home-skeleton" aria-busy="true">
      <div class="skeleton hero-skeleton"></div>
      <div v-for="n in 2" :key="n" class="row-skeleton">
        <div class="skeleton skeleton-title"></div>
        <div class="row-scroll">
          <div v-for="m in 7" :key="m" class="skeleton poster-skeleton"></div>
        </div>
      </div>
    </div>

    <LoadError v-else-if="error" :message="error" @retry="load" />

    <template v-else-if="home">
      <section v-if="hero" class="hero" data-scroll-top>
        <div class="hero-bg">
          <TmdbImage :path="hero.backdrop" :size="bdSize" />
        </div>
        <div class="hero-shade"></div>
        <div class="hero-body">
          <h1 class="hero-title">{{ hero.title }}</h1>
          <p class="hero-meta">
            <span v-if="hero.year">{{ hero.year }}</span>
            <span v-if="formatRating(hero.rating)" class="hero-rating">&#9733; {{ formatRating(hero.rating) }}</span>
            <span>{{ hero.type === 'tv' ? 'Série' : 'Filme' }}</span>
          </p>
          <p class="hero-overview">{{ hero.overview }}</p>
          <div class="hero-actions" data-nav-region="hero" data-nav-axis="h">
            <PfButton variant="primary" data-focus-id="hero-play" @click="playHero">
              <Icon name="play" />
              <span>{{ heroContinue ? 'Continuar' : 'Assistir' }}</span>
            </PfButton>
            <PfButton data-focus-id="hero-list" @click="toggleHeroList">
              <Icon :name="heroInList ? 'check' : 'add'" />
              <span>{{ heroInList ? 'Na minha lista' : 'Minha lista' }}</span>
            </PfButton>
            <PfButton data-focus-id="hero-info" @click="openDetail(hero)">
              <Icon name="info" />
              <span>Detalhes</span>
            </PfButton>
          </div>
        </div>
      </section>

      <ContentRow v-if="cont.length > 0" title="Continuar assistindo" row-id="continue">
        <PosterCard
          v-for="c in cont"
          :key="c.item.type + c.item.id"
          :item="c.item"
          :progress="fraction(c.position_sec, c.duration_sec)"
          :caption="contCaption(c)"
          :focus-id="'cont-' + c.item.type + c.item.id"
          @click="playContinue(c)"
        />
      </ContentRow>

      <ContentRow v-if="list.length > 0" title="Minha lista" row-id="list">
        <PosterCard
          v-for="it in list"
          :key="it.type + it.id"
          :item="it"
          :focus-id="'list-' + it.type + it.id"
          @click="openDetail(it)"
        />
      </ContentRow>

      <ContentRow v-for="row in home.rows" :key="row.id" :title="row.title" :row-id="row.id">
        <PosterCard
          v-for="it in row.items"
          :key="it.type + it.id"
          :item="it"
          :focus-id="'r-' + row.id + '-' + it.type + it.id"
          @click="openDetail(it)"
        />
      </ContentRow>
    </template>
  </main>
</template>
