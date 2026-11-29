<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import PosterCard from '../components/PosterCard.vue'
import PfButton from '../components/PfButton.vue'
import TextField from '../components/TextField.vue'
import OnScreenKeyboard from '../components/OnScreenKeyboard.vue'
import { data } from '../data'
import { errorMessage } from '../data/errors'
import { searchState } from '../stores/searchState'
import { useNativeKeyboard } from '../util/device'
import { focusSelector } from '../nav/manager'
import { focusWhenReady } from '../nav/vue'
import type { Item, MediaType } from '../types'

type Filter = 'all' | MediaType

const router = useRouter()
const native = useNativeKeyboard()

const query = ref(searchState.query)
const filter = ref<Filter>(searchState.filter)
const results = ref<Item[] | null>(null)
const loading = ref(false)
const error = ref('')

const filters: Array<{ value: Filter; label: string }> = [
  { value: 'all', label: 'Tudo' },
  { value: 'movie', label: 'Filmes' },
  { value: 'tv', label: 'Séries' },
]

const empty = computed(() => query.value.trim() === '')

let timer: ReturnType<typeof setTimeout> | null = null
let seq = 0

async function run(): Promise<void> {
  const q = query.value.trim()
  if (!q) {
    results.value = null
    loading.value = false
    error.value = ''
    return
  }
  const mine = ++seq
  loading.value = true
  error.value = ''
  try {
    const items = await data.search(q, filter.value)
    if (mine !== seq) return
    results.value = items
  } catch (e) {
    if (mine !== seq) return
    error.value = errorMessage(e, 'Não foi possível buscar agora.')
    results.value = null
  } finally {
    if (mine === seq) loading.value = false
  }
}

function schedule(): void {
  if (timer !== null) clearTimeout(timer)
  timer = setTimeout(run, 400)
}

watch(query, (v) => {
  searchState.query = v
  schedule()
})
watch(filter, (v) => {
  searchState.filter = v
  if (timer !== null) clearTimeout(timer)
  run()
})

function typeChar(ch: string): void {
  query.value += ch
}
function backspace(): void {
  query.value = query.value.slice(0, -1)
}
function clearQuery(): void {
  query.value = ''
}
async function onDone(): Promise<void> {
  if (timer !== null) clearTimeout(timer)
  await run()
  await nextTick()
  // Leva o foco aos resultados, se houver.
  focusSelector('.search-results [data-focusable]')
}
function goKeyboard(): void {
  focusSelector('[data-focus-id="osk-0-0"]')
}

function open(it: Item): void {
  router.push({ name: 'detail', params: { type: it.type, id: String(it.id) } })
}

onMounted(async () => {
  if (query.value.trim()) await run()
  focusWhenReady('[data-focus-id="search-field"]')
})
onBeforeUnmount(() => {
  if (timer !== null) clearTimeout(timer)
})
</script>

<template>
  <main class="page page-search" :class="{ 'search-split': !native }">
    <div class="search-side">
      <TextField
        v-model="query"
        label="Buscar filmes e séries"
        placeholder="Digite um título"
        :native="native"
        focus-id="search-field"
        autofocus-field
        @submit="run"
        @activate="goKeyboard"
      />
      <div class="search-filters" data-nav-region="filters" data-nav-axis="h" data-nav-exit="up down right">
        <PfButton
          v-for="f in filters"
          :key="f.value"
          variant="chip"
          :selected="filter === f.value"
          :data-focus-id="'filter-' + f.value"
          @click="filter = f.value"
        >
          {{ f.label }}
        </PfButton>
      </div>
      <OnScreenKeyboard v-if="!native" @key="typeChar" @backspace="backspace" @clear="clearQuery" @done="onDone" />
    </div>

    <section class="search-results" aria-live="polite">
      <p v-if="error" class="state-text">{{ error }}</p>
      <p v-else-if="empty" class="state-text">Digite o nome de um filme ou série.</p>
      <div v-else-if="loading && !results" class="poster-grid">
        <div v-for="n in 8" :key="n" class="skeleton poster-skeleton-grid"></div>
      </div>
      <p v-else-if="results && results.length === 0 && !loading" class="state-text">
        Nenhum resultado para “{{ query.trim() }}”.
      </p>
      <div
        v-else-if="results"
        class="poster-grid"
        :class="{ 'is-loading': loading }"
        data-nav-region="results"
        data-nav-exit="up down left"
      >
        <PosterCard
          v-for="it in results"
          :key="it.type + it.id"
          :item="it"
          :focus-id="'res-' + it.type + it.id"
          @click="open(it)"
        />
      </div>
    </section>
  </main>
</template>
