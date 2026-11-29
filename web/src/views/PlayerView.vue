<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import PfButton from '../components/PfButton.vue'
import Icon from '../components/Icon.vue'
import Slider from '../components/Slider.vue'
import PlayerMenu from '../components/PlayerMenu.vue'
import VersionPicker from '../components/VersionPicker.vue'
import { data } from '../data'
import { errorMessage } from '../data/errors'
import { savePrefs, session } from '../stores/session'
import { showToast } from '../stores/toast'
import { mapKey } from '../nav/keys'
import { focusSelector } from '../nav/manager'
import { findAdjacent, seasonsFromSummary, withSeasonEpisodes } from '../util/episodes'
import type { EpRef, SeasonEps } from '../util/episodes'
import { formatSeasonEpisode, formatTime } from '../util/format'
import type { MediaType, PlayRequest, PlayStatus, SubtitleSize, SubtitleTrack } from '../types'

type Phase = 'loading' | 'confirm' | 'failed' | 'playing'

interface FsDoc extends Document {
  webkitFullscreenElement?: Element | null
  webkitExitFullscreen?: () => void
  webkitFullscreenEnabled?: boolean
}
interface FsEl extends HTMLElement {
  webkitRequestFullscreen?: () => void
}

const route = useRoute()
const router = useRouter()

const type = computed(() => route.params.type as MediaType)
const id = computed(() => Number(route.params.id))

function numQuery(v: unknown): number | undefined {
  const raw = Array.isArray(v) ? v[0] : v
  if (typeof raw !== 'string') return undefined
  const n = Number(raw)
  return isFinite(n) && n > 0 ? n : undefined
}
const season = computed(() => (type.value === 'tv' ? numQuery(route.query.season) : undefined))
const episode = computed(() => (type.value === 'tv' ? numQuery(route.query.episode) : undefined))

// ---------------------------------------------------------------------------
// Estado

const root = ref<HTMLElement | null>(null)
const videoEl = ref<HTMLVideoElement | null>(null)
const trackEl = ref<HTMLTrackElement | null>(null)

const phase = ref<Phase>('loading')
const message = ref('Procurando a melhor versão…')
const notice = ref<string | null>(null)
const failMessage = ref('')

const streamUrl = ref('')
const tracks = ref<SubtitleTrack[]>([])
const activeSub = ref<string | null>(null)
const preparingId = ref('')
const subOffset = ref(0)
const appliedOffset = ref(0)
const subText = ref('')
const audioLabel = ref('')

const current = ref(0)
const duration = ref(0)
const bufferedEnd = ref(0)
const paused = ref(true)
const waiting = ref(false)
const waitText = ref('Carregando…')
const ended = ref(false)

const controlsVisible = ref(true)
const menuOpen = ref(false)
const showPicker = ref(false)
const volume = ref(1)
const muted = ref(false)
const fullscreen = ref(false)
const seekFlash = ref('')

const titleName = ref('')
const episodeName = ref('')
const seasonsEps = ref<SeasonEps[]>([])

const cueSize = computed<SubtitleSize>(() =>
  session.profile ? session.profile.prefs.subtitle_size : 'medium',
)

const adjacent = computed<{ prev: EpRef | null; next: EpRef | null }>(() => {
  const s = season.value
  const e = episode.value
  if (type.value !== 'tv' || s === undefined || e === undefined) return { prev: null, next: null }
  return findAdjacent(seasonsEps.value, { season: s, episode: e })
})

const titleLine = computed(() => {
  const s = season.value
  const e = episode.value
  if (type.value === 'tv' && s !== undefined && e !== undefined) {
    const base = (titleName.value ? titleName.value + ' · ' : '') + formatSeasonEpisode(s, e)
    return episodeName.value ? base + ' — ' + episodeName.value : base
  }
  return titleName.value
})

const activeTrack = computed<SubtitleTrack | null>(() => {
  const t = tracks.value.filter((x) => x.id === activeSub.value)[0]
  return t || null
})

const activeTrackUrl = computed(() => {
  const t = activeTrack.value
  if (!t || !t.ready || !t.url) return ''
  return data.subtitleUrl(t.url, appliedOffset.value)
})

const preparingLabel = computed(() => {
  if (!preparingId.value) return ''
  const t = tracks.value.filter((x) => x.id === preparingId.value)[0]
  return 'Preparando legenda…' + (t && t.progress_pct > 0 ? ' ' + t.progress_pct + '%' : '')
})

const fsDoc = document as FsDoc
const fsSupported = !!(fsDoc.fullscreenEnabled || fsDoc.webkitFullscreenEnabled)

// ---------------------------------------------------------------------------
// Variáveis internas (não reativas)

let runToken = 0
let playId = ''
let currentSource: string | undefined
let confirmed = false
let pendingSeek = 0
let wantPlay = true
let recoverAttempts = 0
let recovering = false
let lastRecoverAt = 0
let lastSavedPos = -1
let resumeOverride: number | null = null
let hideTimer: ReturnType<typeof setTimeout> | null = null
let flashTimer: ReturnType<typeof setTimeout> | null = null
let saveTimer: ReturnType<typeof setInterval> | null = null
let offsetTimer: ReturnType<typeof setTimeout> | null = null
let prepToken = 0
let curTrack: TextTrack | null = null
// Modo compat (áudio convertido pelo streamer): o fluxo não tem Range nem duração; buscar um ponto
// longe do que já chegou é pedir a URL de novo com &start=. baseOffset = tempo do filme em que o
// elemento <video> começa (v.currentTime + baseOffset = posição real).
let compatMode = false
let baseOffset = 0
let srcUrl = ''
const cueOrig = new WeakMap<TextTrackCue, [number, number]>()

function tpos(v: HTMLVideoElement): number {
  return v.currentTime + baseOffset
}

/** Define a URL do vídeo; no modo compat, a posição inicial vai em &start= (senão, via pendingSeek). */
function setStream(url: string, at: number): void {
  srcUrl = url
  if (compatMode) {
    baseOffset = at > 0 ? Math.floor(at) : 0
    pendingSeek = 0
    streamUrl.value = baseOffset > 0 ? url + '&start=' + baseOffset : url
  } else {
    baseOffset = 0
    pendingSeek = at
    streamUrl.value = url
  }
  applyCueShift()
}

/** Os cues do WebVTT usam o tempo do filme; o elemento começa em baseOffset: desloca os cues. */
function applyCueShift(): void {
  const tr = curTrack
  if (!tr || !tr.cues) return
  for (let i = 0; i < tr.cues.length; i++) {
    const c = tr.cues[i]
    let o = cueOrig.get(c)
    if (!o) {
      o = [c.startTime, c.endTime]
      cueOrig.set(c, o)
    }
    c.startTime = o[0] - baseOffset
    c.endTime = o[1] - baseOffset
  }
}
let unmounted = false

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => {
    setTimeout(resolve, ms)
  })
}

// ---------------------------------------------------------------------------
// Iniciar a reprodução (busca de fonte na api + acompanhamento do estado)

function resetVideo(): void {
  const v = videoEl.value
  streamUrl.value = ''
  baseOffset = 0
  compatMode = false
  if (v) {
    try {
      v.pause()
      v.removeAttribute('src')
      v.load()
    } catch {
      // ignora
    }
  }
  current.value = 0
  bufferedEnd.value = 0
  paused.value = true
  waiting.value = false
  ended.value = false
  subText.value = ''
  curTrack = null
}

function fail(msg: string): void {
  failMessage.value = msg
  phase.value = 'failed'
}

async function start(): Promise<void> {
  const token = ++runToken
  if (playId) data.endPlay(playId).catch(() => undefined)
  playId = ''
  resetVideo()
  tracks.value = []
  activeSub.value = null
  preparingId.value = ''
  phase.value = 'loading'
  message.value = 'Procurando a melhor versão…'
  notice.value = null
  const body: PlayRequest = { type: type.value, id: id.value }
  if (season.value !== undefined) body.season = season.value
  if (episode.value !== undefined) body.episode = episode.value
  if (currentSource) body.source_id = currentSource
  if (confirmed) body.confirm_suspect = true
  try {
    playId = await data.startPlay(body)
  } catch (e) {
    if (token === runToken) fail(errorMessage(e, 'Não conseguimos iniciar agora. Tente de novo.'))
    return
  }
  if (token !== runToken) return
  await poll(token)
}

async function poll(token: number): Promise<void> {
  const startedAt = Date.now()
  let errors = 0
  while (token === runToken) {
    let st: PlayStatus
    try {
      st = await data.playStatus(playId)
      errors = 0
    } catch (e) {
      errors++
      if (token !== runToken) return
      if (errors >= 3) {
        fail(errorMessage(e, 'Perdemos a conexão com o servidor. Tente de novo.'))
        return
      }
      await sleep(1200)
      continue
    }
    if (token !== runToken) return
    if (st.message) message.value = st.message
    if (st.notice) notice.value = st.notice
    if (st.status === 'ready') {
      await onReady(st, token)
      return
    }
    if (st.status === 'needs_confirmation') {
      phase.value = 'confirm'
      return
    }
    if (st.status === 'failed') {
      fail(st.message || 'Não conseguimos reproduzir esta versão.')
      return
    }
    if (Date.now() - startedAt > 240000) {
      fail('Está demorando mais que o normal. Tente de novo ou escolha outra versão.')
      return
    }
    await sleep(900)
  }
}

async function onReady(st: PlayStatus, token: number): Promise<void> {
  tracks.value = st.subtitle_tracks || []
  audioLabel.value = st.audio_label || ''
  if (st.duration_sec && st.duration_sec > 0) duration.value = st.duration_sec
  let at = resumeOverride !== null ? resumeOverride : st.position_sec || 0
  resumeOverride = null
  if (duration.value > 0 && at > duration.value - 5) at = 0
  compatMode = !!st.compat
  wantPlay = true
  recoverAttempts = 0
  lastSavedPos = -1

  let sub: string | null = st.default_subtitle_id || null
  if (sub && tracks.value.filter((x) => x.id === sub).length === 0) sub = null

  try {
    subOffset.value = await data.getSubtitleOffset(type.value, id.value, season.value, episode.value)
  } catch {
    subOffset.value = 0
  }
  appliedOffset.value = subOffset.value
  if (token !== runToken) return

  setStream(st.stream_url || '', at)
  phase.value = 'playing'
  controlsVisible.value = true
  showControls(true)
  if (sub) selectSub(sub)
}

function confirmSuspect(): void {
  confirmed = true
  start()
}

function retry(): void {
  start()
}

function onPicked(sourceId: string | null, conf: boolean): void {
  currentSource = sourceId || undefined
  confirmed = conf
  start()
}

// ---------------------------------------------------------------------------
// Contexto (título, episódios vizinhos)

async function loadContext(): Promise<void> {
  try {
    const d = await data.detail(type.value, id.value)
    titleName.value = d.title
    if (type.value === 'tv') {
      seasonsEps.value = seasonsFromSummary(d.seasons || [])
      const s = season.value
      if (s !== undefined) {
        try {
          const sd = await data.season(id.value, s)
          const cur = sd.episodes.filter((x) => x.number === episode.value)[0]
          if (cur) episodeName.value = cur.name
          seasonsEps.value = withSeasonEpisodes(
            seasonsEps.value,
            s,
            sd.episodes.map((x) => x.number),
          )
        } catch {
          // fica só com a contagem de episódios
        }
      }
    }
  } catch {
    // o título é opcional na barra
  }
}

// ---------------------------------------------------------------------------
// Eventos do vídeo

function tryPlay(): void {
  const v = videoEl.value
  if (!v) return
  const p = v.play()
  if (p && typeof p.catch === 'function') {
    p.catch(() => {
      paused.value = true
      showControls(true)
    })
  }
}

function onMeta(): void {
  const v = videoEl.value
  if (!v) return
  if (!compatMode && isFinite(v.duration) && v.duration > 0) duration.value = v.duration
  if (pendingSeek > 0) {
    try {
      const maxT = isFinite(v.duration) ? Math.max(0, v.duration - 2) : pendingSeek
      v.currentTime = Math.min(pendingSeek, maxT)
    } catch {
      // alguns navegadores só aceitam depois; segue do início
    }
  }
  pendingSeek = 0
  v.volume = volume.value
  v.muted = muted.value
  if (wantPlay) tryPlay()
}

function onDuration(): void {
  const v = videoEl.value
  if (v && !compatMode && isFinite(v.duration) && v.duration > 0) duration.value = v.duration
}

function updateBuffered(v: HTMLVideoElement): void {
  const b = v.buffered
  let end = 0
  for (let i = 0; i < b.length; i++) {
    if (b.start(i) <= v.currentTime + 0.5 && b.end(i) >= v.currentTime) end = b.end(i) + baseOffset
  }
  bufferedEnd.value = end
}

function onTime(): void {
  const v = videoEl.value
  if (!v) return
  current.value = tpos(v)
  updateBuffered(v)
  if (curTrack) refreshCue()
  if (recoverAttempts > 0 && tpos(v) - lastRecoverAt > 30) recoverAttempts = 0
}

function onProgress(): void {
  const v = videoEl.value
  if (v) updateBuffered(v)
}

function onPlay(): void {
  paused.value = false
  ended.value = false
  scheduleHide()
}

function onPause(): void {
  paused.value = true
  if (phase.value === 'playing') {
    showControls(false)
    saveNow(false, false)
  }
}

function onPlaying(): void {
  paused.value = false
  waiting.value = false
}

function onSeeked(): void {
  const v = videoEl.value
  if (v && ended.value && tpos(v) < duration.value - 1) ended.value = false
}

function onEnded(): void {
  ended.value = true
  paused.value = true
  if (duration.value > 0) current.value = duration.value
  saveNow(false, true)
  controlsVisible.value = true
  nextTick(() => {
    focusSelector(adjacent.value.next ? '[data-focus-id="pl-next"]' : '[data-focus-id="pl-play"]')
  })
}

function onVolume(): void {
  const v = videoEl.value
  if (!v) return
  volume.value = v.volume
  muted.value = v.muted
}

function onVideoError(): void {
  if (!streamUrl.value || recovering || phase.value !== 'playing') return
  const v = videoEl.value
  const at = v ? tpos(v) : current.value
  recoverAttempts++
  if (recoverAttempts > 3) {
    fail('Não conseguimos continuar esta reprodução.')
    return
  }
  recover(at)
}

/** Erro do vídeo (por exemplo, URL expirada): pede o estado de novo e retoma de onde estava. */
async function recover(at: number): Promise<void> {
  recovering = true
  lastRecoverAt = at
  wantPlay = true
  waiting.value = true
  waitText.value = 'Reconectando…'
  const token = runToken
  try {
    const st = await data.playStatus(playId)
    if (token !== runToken) return
    if (st.status === 'ready' && st.stream_url) {
      if (st.subtitle_tracks) tracks.value = st.subtitle_tracks
      streamUrl.value = ''
      await nextTick()
      compatMode = !!st.compat
      setStream(st.stream_url, at)
    } else if (st.status === 'failed') {
      fail(st.message || 'Não conseguimos reproduzir esta versão.')
    } else {
      resumeOverride = at
      start()
    }
  } catch {
    // A reprodução pode ter sido encerrada no servidor: começa de novo no mesmo ponto.
    if (token === runToken) {
      resumeOverride = at
      start()
    }
  } finally {
    recovering = false
    waitText.value = 'Carregando…'
  }
}

// ---------------------------------------------------------------------------
// Progresso

function saveNow(keepalive: boolean, atEnd: boolean): void {
  const v = videoEl.value
  if (!v || phase.value !== 'playing') return
  const dur = !compatMode && isFinite(v.duration) && v.duration > 0 ? v.duration : duration.value
  let pos = tpos(v)
  if (atEnd) pos = dur
  if (!(dur > 0) || !(pos >= 0)) return
  if (pos < 1 && !atEnd) return
  const floored = Math.floor(pos)
  if (floored === lastSavedPos && !atEnd) return
  lastSavedPos = floored
  data
    .saveProgress(
      {
        id: id.value,
        type: type.value,
        season: season.value,
        episode: episode.value,
        position_sec: floored,
        duration_sec: Math.floor(dur),
      },
      { keepalive },
    )
    .catch(() => undefined)
}

function onHidePage(): void {
  saveNow(true, false)
}

function onVisibility(): void {
  if (document.visibilityState === 'hidden') saveNow(true, false)
}

// ---------------------------------------------------------------------------
// Controles

function togglePlay(): void {
  const v = videoEl.value
  if (!v) return
  if (v.paused || v.ended) {
    if (ended.value) {
      seekTo(0)
      ended.value = false
    }
    tryPlay()
  } else {
    wantPlay = false
    v.pause()
  }
  if (!v.paused) wantPlay = true
}

function flash(text: string): void {
  seekFlash.value = text
  if (flashTimer !== null) clearTimeout(flashTimer)
  flashTimer = setTimeout(() => {
    seekFlash.value = ''
  }, 800)
}

function seekTo(sec: number): void {
  const v = videoEl.value
  if (!v) return
  const max = duration.value > 0 ? duration.value : sec
  const t = Math.min(Math.max(0, sec), max)
  if (compatMode) {
    const rel = t - baseOffset
    let inside = false
    for (let i = 0; i < v.buffered.length; i++) {
      if (rel >= v.buffered.start(i) && rel <= v.buffered.end(i) - 1) inside = true
    }
    if (!inside) {
      // fora do que já chegou: recomeça o fluxo no novo ponto
      wantPlay = !v.paused || wantPlay
      waiting.value = true
      ended.value = false
      setStream(srcUrl, t)
      current.value = t
      scheduleHide()
      return
    }
    try {
      v.currentTime = rel
    } catch {
      return
    }
  } else {
    try {
      v.currentTime = t
    } catch {
      return
    }
  }
  current.value = t
  if (t < max - 1) ended.value = false
  scheduleHide()
}

function seekBy(delta: number): void {
  const v = videoEl.value
  if (!v) return
  seekTo(tpos(v) + delta)
  flash(delta > 0 ? '+' + delta + ' s' : '−' + Math.abs(delta) + ' s')
}

function onScrub(sec: number): void {
  current.value = sec
}

function setVolume(val: number): void {
  const v = videoEl.value
  if (!v) return
  v.volume = Math.min(1, Math.max(0, val))
  v.muted = v.volume === 0
  scheduleHide()
}

function toggleMute(): void {
  const v = videoEl.value
  if (!v) return
  v.muted = !v.muted
  if (!v.muted && v.volume === 0) v.volume = 0.5
}

function showControls(focusPlay: boolean): void {
  const was = controlsVisible.value
  controlsVisible.value = true
  scheduleHide()
  if (focusPlay || !was) {
    nextTick(() => {
      focusSelector('[data-focus-id="pl-play"]')
    })
  }
}

function hideControls(): void {
  controlsVisible.value = false
  const a = document.activeElement as HTMLElement | null
  if (a && root.value && root.value.contains(a) && typeof a.blur === 'function') a.blur()
}

function scheduleHide(): void {
  if (hideTimer !== null) clearTimeout(hideTimer)
  hideTimer = setTimeout(() => {
    if (
      phase.value === 'playing' &&
      !paused.value &&
      !menuOpen.value &&
      !showPicker.value &&
      !ended.value
    ) {
      hideControls()
    }
  }, 4000)
}

function onActivity(): void {
  if (phase.value === 'playing') {
    if (!controlsVisible.value) controlsVisible.value = true
    scheduleHide()
  }
}

function onTap(): void {
  if (controlsVisible.value && !paused.value && !ended.value) hideControls()
  else showControls(false)
}

function leave(): void {
  const st = window.history.state as { back?: string | null } | null
  if (st && st.back) router.back()
  else router.replace({ name: 'detail', params: { type: type.value, id: String(id.value) } })
}

function goEpisode(ref: EpRef | null): void {
  if (!ref) return
  saveNow(false, false)
  router.replace({
    name: 'watch',
    params: { type: type.value, id: String(id.value) },
    query: { season: String(ref.season), episode: String(ref.episode) },
  })
}

function fsElement(): Element | null {
  return fsDoc.fullscreenElement || fsDoc.webkitFullscreenElement || null
}

function toggleFs(): void {
  if (fsElement()) {
    if (fsDoc.exitFullscreen) fsDoc.exitFullscreen()
    else if (fsDoc.webkitExitFullscreen) fsDoc.webkitExitFullscreen()
  } else {
    const de = document.documentElement as FsEl
    let r: Promise<void> | undefined
    if (de.requestFullscreen) r = de.requestFullscreen()
    else if (de.webkitRequestFullscreen) de.webkitRequestFullscreen()
    if (r && typeof r.catch === 'function') r.catch(() => undefined)
  }
}

function onFsChange(): void {
  fullscreen.value = fsElement() !== null
}

// Teclas do controle remoto no player: só quando os controles estão escondidos
// (com os controles visíveis, a navegação espacial anda entre os botões).
function onKey(e: KeyboardEvent): void {
  if (e.defaultPrevented || e.ctrlKey || e.altKey || e.metaKey) return
  if (phase.value !== 'playing') return
  if (menuOpen.value || showPicker.value) return
  const k = mapKey(e)
  if (k === null) return
  const stop = (): void => {
    e.preventDefault()
    e.stopPropagation()
  }
  if (k === 'playpause') {
    stop()
    togglePlay()
    showControls(false)
    return
  }
  if (k === 'play') {
    stop()
    if (paused.value) togglePlay()
    return
  }
  if (k === 'pause') {
    stop()
    if (!paused.value) togglePlay()
    return
  }
  if (k === 'forward') {
    stop()
    seekBy(10)
    return
  }
  if (k === 'rewind') {
    stop()
    seekBy(-10)
    return
  }
  if (controlsVisible.value) {
    scheduleHide()
    return
  }
  if (k === 'left') {
    stop()
    seekBy(-10)
  } else if (k === 'right') {
    stop()
    seekBy(10)
  } else if (k === 'up' || k === 'down') {
    stop()
    showControls(true)
  } else if (k === 'ok') {
    stop()
    if (!e.repeat) {
      togglePlay()
      showControls(false)
    }
  }
}

// ---------------------------------------------------------------------------
// Legendas

function cleanCue(t: string): string {
  return t
    .replace(/<[^>]*>/g, '')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
    .replace(/&nbsp;/g, ' ')
}

function refreshCue(): void {
  const tr = curTrack
  if (!tr) {
    subText.value = ''
    return
  }
  const list = tr.activeCues
  let text = ''
  if (list) {
    for (let i = 0; i < list.length; i++) {
      const c = list[i] as VTTCue
      text += (text ? '\n' : '') + cleanCue(c.text || '')
    }
  }
  if (text !== subText.value) subText.value = text
}

/** Liga o <track> atual no modo "hidden": os cues vêm do WebVTT e são desenhados pela interface. */
function setupTrack(): void {
  const el = trackEl.value
  if (!el || !el.track) {
    curTrack = null
    subText.value = ''
    return
  }
  const tr = el.track
  tr.mode = 'hidden'
  if (tr !== curTrack) {
    curTrack = tr
    tr.addEventListener('cuechange', refreshCue)
  }
  applyCueShift()
  refreshCue()
}

watch(activeTrackUrl, async () => {
  subText.value = ''
  curTrack = null
  await nextTick()
  setupTrack()
})

function selectSub(idv: string | null): void {
  prepToken++
  if (idv === null) {
    activeSub.value = null
    preparingId.value = ''
    return
  }
  const t = tracks.value.filter((x) => x.id === idv)[0]
  if (!t) return
  if (t.ready && t.url) {
    activeSub.value = idv
    preparingId.value = ''
    return
  }
  // Legenda embutida ainda não extraída: pede o preparo e acompanha o progresso.
  preparingId.value = idv
  data.prepareSubtitle(playId, idv).catch(() => {
    preparingId.value = ''
    showToast('Não foi possível preparar a legenda agora.')
  })
  pollPrepare(idv, prepToken)
}

async function pollPrepare(idv: string, token: number): Promise<void> {
  while (token === prepToken && preparingId.value === idv) {
    await sleep(1500)
    if (token !== prepToken || preparingId.value !== idv) return
    try {
      const st = await data.playStatus(playId)
      if (token !== prepToken) return
      if (st.subtitle_tracks) tracks.value = st.subtitle_tracks
      const t = tracks.value.filter((x) => x.id === idv)[0]
      if (t && t.ready && t.url) {
        activeSub.value = idv
        preparingId.value = ''
        return
      }
    } catch {
      preparingId.value = ''
      return
    }
  }
}

function adjustOffset(delta: number): void {
  subOffset.value = Math.max(-30000, Math.min(30000, subOffset.value + delta))
  commitOffsetSoon()
}

function resetOffset(): void {
  subOffset.value = 0
  commitOffsetSoon()
}

function commitOffsetSoon(): void {
  if (offsetTimer !== null) clearTimeout(offsetTimer)
  offsetTimer = setTimeout(() => {
    appliedOffset.value = subOffset.value
    data
      .setSubtitleOffset(type.value, id.value, season.value, episode.value, subOffset.value)
      .catch(() => showToast('Não foi possível salvar o ajuste da legenda.'))
  }, 600)
}

function setSize(s: SubtitleSize): void {
  savePrefs({ subtitle_size: s }).catch(() => showToast('Não foi possível salvar a preferência.'))
}

function closeMenu(): void {
  menuOpen.value = false
  scheduleHide()
}

// ---------------------------------------------------------------------------
// Ciclo de vida

watch(phase, async (p) => {
  await nextTick()
  if (p === 'loading' || p === 'confirm' || p === 'failed') focusSelector('[data-autofocus]')
})

onMounted(() => {
  window.addEventListener('keydown', onKey, true)
  window.addEventListener('pagehide', onHidePage)
  document.addEventListener('visibilitychange', onVisibility)
  document.addEventListener('fullscreenchange', onFsChange)
  document.addEventListener('webkitfullscreenchange', onFsChange)
  saveTimer = setInterval(() => {
    if (phase.value === 'playing' && !paused.value) saveNow(false, false)
  }, 10000)
  onFsChange()
  loadContext()
  start()
  nextTick(() => {
    focusSelector('[data-autofocus]')
  })
})

// O aviso de idioma não pode ficar na tela para sempre: some sozinho depois de alguns segundos.
let noticeTimer: ReturnType<typeof setTimeout> | undefined
watch(notice, (v) => {
  if (noticeTimer) clearTimeout(noticeTimer)
  noticeTimer = undefined
  if (v) noticeTimer = setTimeout(() => { notice.value = null }, 8000)
})

onBeforeUnmount(() => {
  if (noticeTimer) clearTimeout(noticeTimer)
  unmounted = true
  saveNow(false, false)
  runToken++
  prepToken++
  window.removeEventListener('keydown', onKey, true)
  window.removeEventListener('pagehide', onHidePage)
  document.removeEventListener('visibilitychange', onVisibility)
  document.removeEventListener('fullscreenchange', onFsChange)
  document.removeEventListener('webkitfullscreenchange', onFsChange)
  if (hideTimer !== null) clearTimeout(hideTimer)
  if (flashTimer !== null) clearTimeout(flashTimer)
  if (offsetTimer !== null) clearTimeout(offsetTimer)
  if (saveTimer !== null) clearInterval(saveTimer)
  if (playId) data.endPlay(playId).catch(() => undefined)
  const v = videoEl.value
  if (v) {
    try {
      v.pause()
      v.removeAttribute('src')
      v.load()
    } catch {
      // ignora
    }
  }
  if (unmounted && fsElement() && fsDoc.exitFullscreen) {
    // Sair do player também sai da tela cheia do navegador.
    try {
      const r = fsDoc.exitFullscreen()
      if (r && typeof r.catch === 'function') r.catch(() => undefined)
    } catch {
      // ignora
    }
  }
})
</script>

<template>
  <div
    ref="root"
    class="player"
    :class="{ 'controls-off': !controlsVisible }"
    @mousemove="onActivity"
    @touchstart.passive="onActivity"
  >
    <video
      ref="videoEl"
      class="player-video"
      :src="streamUrl || undefined"
      playsinline
      preload="auto"
      tabindex="-1"
      @loadedmetadata="onMeta"
      @durationchange="onDuration"
      @timeupdate="onTime"
      @progress="onProgress"
      @play="onPlay"
      @pause="onPause"
      @playing="onPlaying"
      @waiting="waiting = true"
      @canplay="waiting = false"
      @seeked="onSeeked"
      @ended="onEnded"
      @volumechange="onVolume"
      @error="onVideoError"
    >
      <track
        v-if="activeTrackUrl"
        :key="activeTrackUrl"
        ref="trackEl"
        kind="subtitles"
        :label="activeTrack ? activeTrack.label : ''"
        :srclang="activeTrack ? activeTrack.lang : ''"
        :src="activeTrackUrl"
        @load="setupTrack"
      />
    </video>

    <div v-if="phase === 'playing'" class="player-tap" @click="onTap"></div>

    <div
      v-if="phase === 'playing' && subText"
      class="player-cue"
      :class="['cue-' + cueSize, controlsVisible ? 'cue-raised' : '']"
    >
      <span class="cue-text">{{ subText }}</span>
    </div>

    <!-- Carregando -->
    <div v-if="phase === 'loading'" class="player-state" role="status">
      <span class="brand">Pirateflix</span>
      <p class="state-title">{{ message }}</p>
      <div class="indeterminate"><span></span></div>
      <div class="state-actions" data-nav-region="state" data-nav-axis="h">
        <PfButton data-autofocus data-focus-id="pl-cancel" @click="leave">
          <Icon name="back" />
          <span>Voltar</span>
        </PfButton>
      </div>
    </div>

    <!-- Arquivo incomum: pede confirmação -->
    <div v-else-if="phase === 'confirm'" class="player-state">
      <Icon name="warning" class="state-icon" />
      <p class="state-title">Este arquivo parece incomum. Reproduzir mesmo assim?</p>
      <div class="state-actions" data-nav-region="state" data-nav-axis="h">
        <PfButton variant="primary" data-autofocus data-focus-id="pl-confirm" @click="confirmSuspect">
          Reproduzir mesmo assim
        </PfButton>
        <PfButton data-focus-id="pl-other" @click="showPicker = true">Escolher outra versão</PfButton>
        <PfButton data-focus-id="pl-cancel" @click="leave">Voltar</PfButton>
      </div>
    </div>

    <!-- Falhou -->
    <div v-else-if="phase === 'failed'" class="player-state">
      <Icon name="warning" class="state-icon" />
      <p class="state-title">{{ failMessage }}</p>
      <div class="state-actions" data-nav-region="state" data-nav-axis="h">
        <PfButton variant="primary" data-autofocus data-focus-id="pl-retry" @click="retry">
          Tentar de novo
        </PfButton>
        <PfButton data-focus-id="pl-other" @click="showPicker = true">Escolher outra versão</PfButton>
        <PfButton data-focus-id="pl-cancel" @click="leave">Voltar</PfButton>
      </div>
    </div>

    <!-- Reproduzindo -->
    <template v-else>
      <div v-if="notice" class="player-notice">{{ notice }}</div>
      <div v-if="preparingLabel" class="player-chip" role="status">{{ preparingLabel }}</div>
      <div v-if="waiting && !ended" class="player-wait" role="status">
        <span class="spinner"></span>
        <span>{{ waitText }}</span>
      </div>
      <div v-if="seekFlash" class="player-flash">{{ seekFlash }}</div>
      <div v-if="ended" class="player-end">{{ type === 'tv' ? 'Fim do episódio' : 'Fim do filme' }}</div>

      <div v-show="controlsVisible" class="player-top" data-nav-region="topbar" data-nav-axis="h">
        <PfButton variant="ghost" data-focus-id="pl-back" @click="leave">
          <Icon name="back" />
          <span class="btn-label">Voltar</span>
        </PfButton>
        <span class="player-title">{{ titleLine }}</span>
      </div>

      <div v-show="controlsVisible" class="player-bottom">
        <div class="player-seek" data-nav-region="seek" data-nav-axis="h">
          <span class="time">{{ formatTime(current) }}</span>
          <Slider
            class="seek-slider"
            :model-value="current"
            :max="duration"
            :step="10"
            :buffered="bufferedEnd"
            label="Posição do vídeo"
            focus-id="pl-seek"
            @change="seekTo"
            @scrub="onScrub"
          />
          <span class="time">{{ formatTime(duration) }}</span>
        </div>

        <div class="player-buttons" data-scroll-x data-nav-region="controls" data-nav-axis="h">
          <PfButton v-if="adjacent.prev" data-focus-id="pl-prev" @click="goEpisode(adjacent.prev)">
            <Icon name="prev" />
            <span class="btn-label">Anterior</span>
          </PfButton>
          <PfButton data-focus-id="pl-rew" @click="seekBy(-10)">
            <Icon name="rewind" />
            <span class="btn-label">10 s</span>
          </PfButton>
          <PfButton variant="primary" data-focus-id="pl-play" @click="togglePlay">
            <Icon :name="paused ? 'play' : 'pause'" />
            <span class="btn-label">{{ ended ? 'Ver de novo' : paused ? 'Reproduzir' : 'Pausar' }}</span>
          </PfButton>
          <PfButton data-focus-id="pl-fwd" @click="seekBy(10)">
            <Icon name="forward" />
            <span class="btn-label">10 s</span>
          </PfButton>
          <PfButton
            v-if="adjacent.next"
            :variant="ended ? 'primary' : 'secondary'"
            data-focus-id="pl-next"
            @click="goEpisode(adjacent.next)"
          >
            <span class="btn-label">Próximo episódio</span>
            <Icon name="next" />
          </PfButton>
          <span class="spacer"></span>
          <PfButton variant="ghost" data-focus-id="pl-mute" @click="toggleMute">
            <Icon :name="muted || volume === 0 ? 'mute' : 'volume'" />
          </PfButton>
          <Slider
            class="volume-slider"
            :model-value="muted ? 0 : volume"
            :max="1"
            :step="0.1"
            label="Volume"
            focus-id="pl-volume"
            lock-arrows
            @change="setVolume"
          />
          <PfButton variant="ghost" data-focus-id="pl-subs" @click="menuOpen = true">
            <Icon name="subtitles" />
            <span class="btn-label">Áudio e legendas</span>
          </PfButton>
          <PfButton v-if="fsSupported" variant="ghost" data-focus-id="pl-fs" @click="toggleFs">
            <Icon :name="fullscreen ? 'fullscreen_exit' : 'fullscreen'" />
          </PfButton>
        </div>
      </div>
    </template>

    <PlayerMenu
      v-if="menuOpen"
      :tracks="tracks"
      :active-id="activeSub"
      :audio-label="audioLabel"
      :offset-ms="subOffset"
      :size="cueSize"
      :preparing-id="preparingId"
      @select="selectSub"
      @offset="adjustOffset"
      @reset-offset="resetOffset"
      @size="setSize"
      @close="closeMenu"
    />

    <VersionPicker
      v-if="showPicker"
      :type="type"
      :id="id"
      :season="season"
      :episode="episode"
      @close="showPicker = false"
      @picked="onPicked"
    />
  </div>
</template>
