// Implementação MOCK (modo demonstração): tudo local, sem servidor.
// Login de teste fixo; progresso, lista e preferências ficam no localStorage.
// Obs. para testes: a versão "v3" é marcada como incomum (pede confirmação) e a
// "v4" sempre falha (para ver "Tentar de novo" / "Escolher outra versão").
import type {
  AdminProfile,
  AdminSession,
  ChosenBody,
  ContinueEntry,
  Home,
  Id,
  Item,
  ItemDetail,
  MediaType,
  MeResponse,
  PlayRequest,
  PlayStatus,
  Prefs,
  Profile,
  ProgressBody,
  ProgressEntry,
  SeasonDetail,
  SubtitleTrack,
  SystemStatus,
  Version,
  VersionsQuery,
  VersionsResponse,
} from '../types'
import type { DataSource } from './source'
import { HttpError } from './errors'
import { detailOf, homeOf, itemById, searchItems, seasonOf } from './mockData'
import { findAdjacent, seasonsFromSummary } from '../util/episodes'
import { getItem, readJSON, removeItem, setItem, writeJSON } from '../util/storage'

const STATE_KEY = 'pf_mock_state'
const LOGGED_KEY = 'pf_mock_logged'

export const MOCK_USER = 'teste'
export const MOCK_PASSWORD = 'teste'

/** Vídeo de exemplo público (Big Buck Bunny, ~10 min). */
const SAMPLE_VIDEO = 'https://storage.googleapis.com/gtv-videos-bucket/sample/BigBuckBunny.mp4'
const SAMPLE_DURATION = 596

const UNUSUAL_ID = 'v3'
const FAIL_ID = 'v4'

interface ProgressRec {
  type: MediaType
  id: number
  season: number
  episode: number
  position_sec: number
  duration_sec: number
  completed: boolean
  updated_at: string
}

interface MockState {
  prefs: Prefs
  list: Array<{ type: MediaType; id: number; added: string }>
  progress: { [key: string]: ProgressRec }
  chosen: { [key: string]: string }
  offsets: { [key: string]: number }
  profiles: AdminProfile[]
  sessions: AdminSession[]
  password: string
}

function nowIso(): string {
  return new Date().toISOString()
}

function agoIso(minutes: number): string {
  return new Date(Date.now() - minutes * 60000).toISOString()
}

function defaults(): MockState {
  return {
    prefs: {
      audio_lang: 'pt-br',
      subtitle_lang: 'pt-br',
      auto_subtitle: true,
      subtitle_size: 'medium',
      quality: 'auto',
    },
    list: [],
    progress: {},
    chosen: {},
    offsets: {},
    profiles: [
      { id: 1, username: MOCK_USER, is_admin: true, created_at: agoIso(60 * 24 * 10), devices: 1 },
      { id: 2, username: 'perfil-teste-2', is_admin: false, created_at: agoIso(60 * 24 * 3), devices: 1 },
    ],
    sessions: [
      {
        id: 'sess-current',
        profile_id: 1,
        username: MOCK_USER,
        device_name: 'Computador',
        created_at: agoIso(60 * 5),
        last_used_at: agoIso(1),
        current: true,
      },
      {
        id: 'sess-2',
        profile_id: 2,
        username: 'perfil-teste-2',
        device_name: 'Celular',
        created_at: agoIso(60 * 30),
        last_used_at: agoIso(90),
        current: false,
      },
    ],
    password: MOCK_PASSWORD,
  }
}

let state: MockState | null = null

function st(): MockState {
  if (state) return state
  const base = defaults()
  const saved = readJSON<Partial<MockState> | null>(STATE_KEY, null)
  state = saved
    ? {
        prefs: { ...base.prefs, ...(saved.prefs || {}) },
        list: saved.list || base.list,
        progress: saved.progress || base.progress,
        chosen: saved.chosen || base.chosen,
        offsets: saved.offsets || base.offsets,
        profiles: saved.profiles || base.profiles,
        sessions: saved.sessions || base.sessions,
        password: saved.password || base.password,
      }
    : base
  return state
}

function save(): void {
  if (state) writeJSON(STATE_KEY, state)
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => {
    setTimeout(resolve, ms)
  })
}

function isLogged(): boolean {
  return getItem(LOGGED_KEY) === '1'
}

function profile(): Profile {
  return { id: 1, username: MOCK_USER, is_admin: true, prefs: { ...st().prefs } }
}

function progressKey(type: MediaType, id: number, season?: number, episode?: number): string {
  return type + ':' + id + ':' + (season || 0) + ':' + (episode || 0)
}

function chosenKey(type: MediaType, id: number, season?: number): string {
  return type + ':' + id + ':' + (season || 0)
}

// ---------------------------------------------------------------------------
// Versões

const VERSIONS: Version[] = [
  { id: 'v1', quality: '1080p', audio: 'pt-br', audio_probable: false, size_bytes: 2254857830, availability: 'good', recommended: true, warning: null },
  { id: 'v2', quality: '720p', audio: 'en', audio_probable: false, size_bytes: 1288490189, availability: 'medium', recommended: false, warning: null },
  { id: UNUSUAL_ID, quality: '2160p', audio: 'multi', audio_probable: true, size_bytes: 9019431321, availability: 'low', recommended: false, warning: 'unusual' },
  { id: FAIL_ID, quality: '480p', audio: 'pt-br', audio_probable: true, size_bytes: 681574400, availability: 'low', recommended: false, warning: null },
]

function audioLabelOf(versionId: string): string {
  if (versionId === 'v2') return 'Inglês'
  if (versionId === UNUSUAL_ID) return 'Multiáudio'
  return 'Português (Brasil)'
}

// ---------------------------------------------------------------------------
// Reprodução simulada

interface MockPlay {
  req: PlayRequest
  t0: number
  prepared: { [trackId: string]: number }
}

const plays: { [id: string]: MockPlay } = {}
let playCounter = 0

function tracksFor(p: MockPlay): SubtitleTrack[] {
  const prepared = p.prepared['s3']
  let pct = 0
  if (prepared) pct = Math.min(100, Math.floor((Date.now() - prepared) / 60))
  const ready3 = pct >= 100
  return [
    { id: 's1', label: 'Português (Brasil)', lang: 'pt-br', source: 'file', ready: true, progress_pct: 100, url: 'mock-sub:s1' },
    { id: 's2', label: 'Inglês', lang: 'en', source: 'file', ready: true, progress_pct: 100, url: 'mock-sub:s2' },
    {
      id: 's3',
      label: 'Português (do arquivo)',
      lang: 'pt-br',
      source: 'embedded',
      ready: ready3,
      progress_pct: pct,
      url: ready3 ? 'mock-sub:s3' : null,
    },
  ]
}

function two(n: number): string {
  return n < 10 ? '0' + n : String(n)
}

function vttTime(ms: number): string {
  const total = Math.max(0, Math.round(ms))
  const h = Math.floor(total / 3600000)
  const mi = Math.floor((total % 3600000) / 60000)
  const se = Math.floor((total % 60000) / 1000)
  const mm = total % 1000
  const msStr = mm < 10 ? '00' + mm : mm < 100 ? '0' + mm : String(mm)
  return two(h) + ':' + two(mi) + ':' + two(se) + '.' + msStr
}

function mockVtt(trackId: string, offsetMs: number): string {
  const english = trackId === 's2'
  let out = 'WEBVTT\n\n'
  for (let i = 0; i < 120; i++) {
    const start = 1000 + i * 5000 + offsetMs
    const end = start + 3000
    if (end <= 0) continue
    const line1 = english ? 'Sample subtitle ' + (i + 1) : 'Legenda de teste ' + (i + 1)
    const line2 = english
      ? 'Use this text to check the timing.'
      : 'Use este texto para conferir a sincronia.'
    out += vttTime(start) + ' --> ' + vttTime(end) + '\n' + line1 + '\n' + line2 + '\n\n'
  }
  return out
}

// ---------------------------------------------------------------------------

export const mockSource: DataSource = {
  isMock: true,

  setUnauthorizedHandler() {
    // Sem servidor: nada a fazer.
  },

  async login(username, password, deviceName) {
    await delay(300)
    if (username.trim().toLowerCase() !== MOCK_USER || password !== st().password) {
      throw new HttpError(401, 'invalid_credentials', 'Usuário ou senha incorretos.')
    }
    setItem(LOGGED_KEY, '1')
    const cur = st().sessions.filter((x) => x.current)[0]
    if (cur) cur.device_name = deviceName
    save()
    return profile()
  },
  async logout() {
    removeItem(LOGGED_KEY)
  },
  async me(): Promise<MeResponse> {
    if (!isLogged()) throw new HttpError(401, 'unauthorized', 'Entre para continuar.')
    const cur = st().sessions.filter((x) => x.current)[0]
    return {
      profile: profile(),
      session: { id: cur ? cur.id : 'sess-current', device_name: cur ? cur.device_name : 'Computador' },
    }
  },
  async updatePrefs(prefs: Partial<Prefs>) {
    st().prefs = { ...st().prefs, ...prefs }
    save()
    return profile()
  },
  async changePassword(current, next) {
    await delay(200)
    if (current !== st().password) {
      throw new HttpError(400, 'wrong_password', 'A senha atual está incorreta.')
    }
    st().password = next
    save()
  },

  async adminProfiles(): Promise<AdminProfile[]> {
    const s = st()
    return s.profiles.map((p) => ({
      ...p,
      devices: s.sessions.filter((x) => x.profile_id === p.id).length,
    }))
  },
  async adminCreateProfile(username, _password, isAdmin) {
    await delay(200)
    const s = st()
    const name = username.trim()
    if (s.profiles.some((p) => p.username.toLowerCase() === name.toLowerCase())) {
      throw new HttpError(409, 'username_taken', 'Já existe um perfil com esse nome de usuário.')
    }
    let maxId = 0
    s.profiles.forEach((p) => {
      if (typeof p.id === 'number' && p.id > maxId) maxId = p.id
    })
    const created: AdminProfile = {
      id: maxId + 1,
      username: name,
      is_admin: isAdmin,
      created_at: nowIso(),
      devices: 0,
    }
    s.profiles.push(created)
    save()
    return created
  },
  async adminDeleteProfile(id: Id) {
    const s = st()
    if (String(id) === '1') {
      throw new HttpError(400, 'cannot_delete_self', 'Você não pode remover o seu próprio perfil.')
    }
    s.profiles = s.profiles.filter((p) => String(p.id) !== String(id))
    s.sessions = s.sessions.filter((x) => String(x.profile_id) !== String(id))
    save()
  },
  async adminResetPassword(id: Id, password: string) {
    if (String(id) === '1') st().password = password
    st().sessions = st().sessions.filter((x) => String(x.profile_id) !== String(id) || x.current)
    save()
  },
  async adminSessions(): Promise<AdminSession[]> {
    return st().sessions.map((x) => ({ ...x }))
  },
  async adminRevokeSession(id: Id) {
    st().sessions = st().sessions.filter((x) => String(x.id) !== String(id))
    save()
  },
  async adminRevokeProfileSessions(profileId: Id) {
    st().sessions = st().sessions.filter(
      (x) => String(x.profile_id) !== String(profileId) || x.current,
    )
    save()
  },

  async home(): Promise<Home> {
    await delay(250)
    return homeOf()
  },
  async search(q, type) {
    await delay(200)
    return searchItems(q, type)
  },
  async detail(type, id): Promise<ItemDetail> {
    await delay(200)
    const d = detailOf(type, id)
    if (!d) throw new HttpError(404, 'not_found', 'Não encontramos este título.')
    return d
  },
  async season(id, n): Promise<SeasonDetail> {
    await delay(150)
    const s = seasonOf(id, n)
    if (!s) throw new HttpError(404, 'not_found', 'Não encontramos esta temporada.')
    return s
  },

  async getList(): Promise<Item[]> {
    const out: Item[] = []
    const list = st().list.slice().sort((a, b) => (a.added < b.added ? 1 : -1))
    list.forEach((e) => {
      const it = itemById(e.type, e.id)
      if (it) out.push(it)
    })
    return out
  },
  async addToList(type, id) {
    const s = st()
    if (!s.list.some((e) => e.type === type && e.id === id)) {
      s.list.push({ type, id, added: nowIso() })
      save()
    }
  },
  async removeFromList(type, id) {
    const s = st()
    s.list = s.list.filter((e) => !(e.type === type && e.id === id))
    save()
  },
  async saveProgress(body: ProgressBody) {
    const completed = body.duration_sec > 0 && body.position_sec / body.duration_sec >= 0.9
    st().progress[progressKey(body.type, body.id, body.season, body.episode)] = {
      type: body.type,
      id: body.id,
      season: body.season || 0,
      episode: body.episode || 0,
      position_sec: body.position_sec,
      duration_sec: body.duration_sec,
      completed,
      updated_at: nowIso(),
    }
    save()
  },
  async continueWatching(): Promise<ContinueEntry[]> {
    const latest: { [title: string]: ProgressRec } = {}
    const recs = st().progress
    Object.keys(recs).forEach((k) => {
      const r = recs[k]
      const t = r.type + ':' + r.id
      if (!latest[t] || r.updated_at > latest[t].updated_at) latest[t] = r
    })
    const out: ContinueEntry[] = []
    Object.keys(latest).forEach((t) => {
      const r = latest[t]
      const item = itemById(r.type, r.id)
      if (!item) return
      let season = r.season
      let episode = r.episode
      let position = r.position_sec
      let duration = r.duration_sec
      if (r.completed) {
        if (r.type !== 'tv') return
        const d = detailOf('tv', r.id)
        const next = d && d.seasons ? findAdjacent(seasonsFromSummary(d.seasons), { season, episode }).next : null
        if (!next) return
        season = next.season
        episode = next.episode
        position = 0
        duration = 0
      }
      const entry: ContinueEntry = {
        item,
        position_sec: position,
        duration_sec: duration,
        updated_at: r.updated_at,
      }
      if (r.type === 'tv') {
        entry.season = season
        entry.episode = episode
        const sd = seasonOf(r.id, season)
        const ep = sd ? sd.episodes.filter((x) => x.number === episode)[0] : undefined
        if (ep) entry.episode_name = ep.name
      }
      out.push(entry)
    })
    out.sort((a, b) => (a.updated_at < b.updated_at ? 1 : -1))
    return out
  },
  async titleProgress(type, id): Promise<ProgressEntry[]> {
    const out: ProgressEntry[] = []
    const recs = st().progress
    Object.keys(recs).forEach((k) => {
      const r = recs[k]
      if (r.type === type && r.id === id) {
        out.push({
          season: r.season,
          episode: r.episode,
          position_sec: r.position_sec,
          duration_sec: r.duration_sec,
          completed: r.completed,
        })
      }
    })
    return out
  },
  async clearHistory() {
    st().progress = {}
    save()
  },

  async versions(q: VersionsQuery): Promise<VersionsResponse> {
    await delay(900)
    const chosen = st().chosen[chosenKey(q.type, q.id, q.season)]
    return { chosen_id: chosen || null, versions: VERSIONS.map((v) => ({ ...v })) }
  },
  async setChosen(body: ChosenBody) {
    st().chosen[chosenKey(body.type, body.id, body.season)] = body.source_id
    save()
  },
  async clearChosen(type, id, season) {
    delete st().chosen[chosenKey(type, id, season)]
    save()
  },
  async startPlay(body: PlayRequest) {
    playCounter++
    const id = 'play-' + playCounter
    plays[id] = { req: { ...body }, t0: Date.now(), prepared: {} }
    return id
  },
  async playStatus(playId): Promise<PlayStatus> {
    const p = plays[playId]
    if (!p) throw new HttpError(404, 'not_found', 'Esta reprodução não está mais disponível.')
    const sourceId =
      p.req.source_id || st().chosen[chosenKey(p.req.type, p.req.id, p.req.season)] || 'v1'
    const el = Date.now() - p.t0

    if (sourceId === UNUSUAL_ID && !p.req.confirm_suspect) {
      return {
        status: 'needs_confirmation',
        message: 'Este arquivo parece incomum. Reproduzir mesmo assim?',
        notice: null,
      }
    }
    if (sourceId === FAIL_ID) {
      if (el < 1500) return { status: 'connecting', message: 'Preparando…', notice: null }
      return {
        status: 'failed',
        message: 'Não conseguimos reproduzir esta versão.',
        notice: null,
      }
    }
    if (el < 1000) return { status: 'searching', message: 'Procurando a melhor versão…', notice: null }
    if (el < 2000) return { status: 'connecting', message: 'Preparando…', notice: null }
    if (el < 3000) return { status: 'preparing', message: 'Quase lá…', notice: null }

    const rec = st().progress[progressKey(p.req.type, p.req.id, p.req.season, p.req.episode)]
    const position = rec && !rec.completed ? Math.min(rec.position_sec, SAMPLE_DURATION - 10) : 0
    const prefs = st().prefs
    const defSub = prefs.auto_subtitle ? (prefs.subtitle_lang === 'en' ? 's2' : 's1') : null
    return {
      status: 'ready',
      message: 'Pronto.',
      notice:
        sourceId === 'v2'
          ? 'Não achamos versão dublada; reproduzindo em inglês com legenda em português.'
          : null,
      stream_url: SAMPLE_VIDEO,
      expires_at: new Date(Date.now() + 4 * 3600 * 1000).toISOString(),
      version_id: sourceId,
      position_sec: position,
      duration_sec: SAMPLE_DURATION,
      audio_label: audioLabelOf(sourceId),
      subtitle_tracks: tracksFor(p),
      default_subtitle_id: defSub,
    }
  },
  async prepareSubtitle(playId, trackId) {
    const p = plays[playId]
    if (p && !p.prepared[trackId]) p.prepared[trackId] = Date.now()
  },
  async endPlay(playId) {
    delete plays[playId]
  },
  async getSubtitleOffset(type, id, season, episode) {
    return st().offsets[progressKey(type, id, season, episode)] || 0
  },
  async setSubtitleOffset(type, id, season, episode, offsetMs) {
    st().offsets[progressKey(type, id, season, episode)] = offsetMs
    save()
    return offsetMs
  },
  subtitleUrl(url, offsetMs) {
    if (url.indexOf('mock-sub:') === 0) {
      const trackId = url.substring('mock-sub:'.length)
      return 'data:text/vtt;charset=utf-8,' + encodeURIComponent(mockVtt(trackId, offsetMs))
    }
    if (!offsetMs) return url
    return url + (url.indexOf('?') >= 0 ? '&' : '?') + 'offset_ms=' + Math.round(offsetMs)
  },

  async status(): Promise<SystemStatus> {
    return { search: 'ok', streaming: 'ok', database: 'ok' }
  },
}
