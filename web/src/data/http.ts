// Implementação HTTP do contrato da api (plan.md, seção 12.2).
// Autenticação: cookie `pf_session` (enviado pelo navegador) e, como reserva
// para TVs que não mantêm cookie, o token em localStorage enviado como Bearer.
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
  SystemStatus,
  VersionsQuery,
  VersionsResponse,
} from '../types'
import type { DataSource } from './source'
import { HttpError, defaultMessage } from './errors'
import { getItem, removeItem, setItem } from '../util/storage'

const TOKEN_KEY = 'pf_token'

type QueryValue = string | number | boolean | null | undefined

function qs(params: { [key: string]: QueryValue }): string {
  const parts: string[] = []
  Object.keys(params).forEach((k) => {
    const v = params[k]
    if (v === undefined || v === null || v === '') return
    parts.push(encodeURIComponent(k) + '=' + encodeURIComponent(String(v)))
  })
  return parts.length > 0 ? '?' + parts.join('&') : ''
}

let unauthorized: () => void = () => {}

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  opts: { keepalive?: boolean } = {},
): Promise<T> {
  const headers: { [key: string]: string } = { Accept: 'application/json' }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const token = getItem(TOKEN_KEY)
  if (token) headers['Authorization'] = 'Bearer ' + token

  let res: Response
  try {
    res = await fetch('/api' + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: 'same-origin',
      keepalive: opts.keepalive,
    })
  } catch {
    throw new HttpError(
      0,
      'network',
      'Sem conexão com o servidor. Verifique a rede e tente de novo.',
    )
  }

  if (res.status === 204) return undefined as T

  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  let payload: any = null
  try {
    const text = await res.text()
    if (text) payload = JSON.parse(text)
  } catch {
    payload = null
  }

  if (!res.ok) {
    const code =
      payload && typeof payload.error === 'string' ? (payload.error as string) : 'http_' + res.status
    const message =
      payload && typeof payload.message === 'string' && payload.message
        ? (payload.message as string)
        : defaultMessage(res.status)
    const retry =
      payload && typeof payload.retry_after_sec === 'number' ? (payload.retry_after_sec as number) : null
    if (res.status === 401 && path.indexOf('/auth/login') !== 0) {
      removeItem(TOKEN_KEY)
      unauthorized()
    }
    throw new HttpError(res.status, code, message, retry)
  }
  return payload as T
}

function segment(type: MediaType, id: number): string {
  return type + '/' + id
}

export const httpSource: DataSource = {
  isMock: false,

  setUnauthorizedHandler(fn) {
    unauthorized = fn
  },

  async login(username, password, deviceName) {
    const r = await request<{ token: string; profile: Profile }>('POST', '/auth/login', {
      username,
      password,
      device_name: deviceName,
    })
    if (r && r.token) setItem(TOKEN_KEY, r.token)
    return r.profile
  },
  async logout() {
    try {
      await request<void>('POST', '/auth/logout')
    } finally {
      removeItem(TOKEN_KEY)
    }
  },
  me() {
    return request<MeResponse>('GET', '/me')
  },
  updatePrefs(prefs: Partial<Prefs>) {
    return request<Profile>('PATCH', '/me', { prefs })
  },
  changePassword(current, next) {
    return request<void>('PUT', '/me/password', { current, new: next })
  },

  adminProfiles() {
    return request<AdminProfile[]>('GET', '/admin/profiles')
  },
  adminCreateProfile(username, password, isAdmin) {
    return request<AdminProfile>('POST', '/admin/profiles', {
      username,
      password,
      is_admin: isAdmin,
    })
  },
  adminDeleteProfile(id: Id) {
    return request<void>('DELETE', '/admin/profiles/' + encodeURIComponent(String(id)))
  },
  adminResetPassword(id: Id, password: string) {
    return request<void>('PUT', '/admin/profiles/' + encodeURIComponent(String(id)) + '/password', {
      password,
    })
  },
  adminSessions() {
    return request<AdminSession[]>('GET', '/admin/sessions')
  },
  adminRevokeSession(id: Id) {
    return request<void>('DELETE', '/admin/sessions/' + encodeURIComponent(String(id)))
  },
  adminRevokeProfileSessions(profileId: Id) {
    return request<void>(
      'DELETE',
      '/admin/profiles/' + encodeURIComponent(String(profileId)) + '/sessions',
    )
  },

  home() {
    return request<Home>('GET', '/catalog/home')
  },
  async search(q, type) {
    const r = await request<{ items: Item[] }>('GET', '/catalog/search' + qs({ q, type }))
    return r.items || []
  },
  detail(type, id) {
    return request<ItemDetail>('GET', '/catalog/' + segment(type, id))
  },
  season(id, n) {
    return request<SeasonDetail>('GET', '/catalog/tv/' + id + '/season/' + n)
  },

  async getList() {
    const r = await request<{ items: Item[] }>('GET', '/list')
    return r.items || []
  },
  addToList(type, id) {
    return request<void>('PUT', '/list/' + segment(type, id))
  },
  removeFromList(type, id) {
    return request<void>('DELETE', '/list/' + segment(type, id))
  },
  saveProgress(body: ProgressBody, opts) {
    return request<void>('PUT', '/progress', body, { keepalive: opts ? opts.keepalive : false })
  },
  async continueWatching() {
    const r = await request<{ items: ContinueEntry[] }>('GET', '/progress/continue')
    return r.items || []
  },
  async titleProgress(type, id) {
    const r = await request<{ entries: ProgressEntry[] }>('GET', '/progress/' + segment(type, id))
    return r.entries || []
  },
  clearHistory() {
    return request<void>('DELETE', '/progress')
  },

  versions(q: VersionsQuery) {
    return request<VersionsResponse>(
      'GET',
      '/play/versions' + qs({ type: q.type, id: q.id, season: q.season, episode: q.episode }),
    )
  },
  setChosen(body: ChosenBody) {
    return request<void>('PUT', '/play/chosen', body)
  },
  clearChosen(type, id, season) {
    return request<void>('DELETE', '/play/chosen' + qs({ type, id, season }))
  },
  async startPlay(body: PlayRequest) {
    const r = await request<{ play_id: string }>('POST', '/play', body)
    return r.play_id
  },
  playStatus(playId) {
    return request<PlayStatus>('GET', '/play/' + encodeURIComponent(playId))
  },
  prepareSubtitle(playId, trackId) {
    return request<void>(
      'POST',
      '/play/' + encodeURIComponent(playId) + '/subtitles/' + encodeURIComponent(trackId) + '/prepare',
    )
  },
  endPlay(playId) {
    return request<void>('DELETE', '/play/' + encodeURIComponent(playId))
  },
  async getSubtitleOffset(type, id, season, episode) {
    const r = await request<{ offset_ms: number }>(
      'GET',
      '/play/subtitle-offset' + qs({ type, id, season, episode }),
    )
    return r && typeof r.offset_ms === 'number' ? r.offset_ms : 0
  },
  async setSubtitleOffset(type, id, season, episode, offsetMs) {
    const r = await request<{ offset_ms: number }>(
      'PUT',
      '/play/subtitle-offset' + qs({ type, id, season, episode }),
      { offset_ms: Math.round(offsetMs) },
    )
    return r && typeof r.offset_ms === 'number' ? r.offset_ms : offsetMs
  },
  subtitleUrl(url, offsetMs) {
    if (!offsetMs) return url
    return url + (url.indexOf('?') >= 0 ? '&' : '?') + 'offset_ms=' + Math.round(offsetMs)
  },

  status() {
    return request<SystemStatus>('GET', '/status')
  },
}
