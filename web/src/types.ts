// Tipos do contrato HTTP da api (plan.md, seção 12.2).

export type MediaType = 'movie' | 'tv'
export type Id = number | string

export type AudioLang = 'pt-br' | 'en'
export type SubtitleSize = 'small' | 'medium' | 'large'
export type Quality = 'auto' | 'light' | 'best'

export interface Prefs {
  audio_lang: AudioLang
  subtitle_lang: AudioLang
  auto_subtitle: boolean
  subtitle_size: SubtitleSize
  quality: Quality
}

export interface Profile {
  id: Id
  username: string
  is_admin: boolean
  prefs: Prefs
}

export interface SessionInfo {
  id: Id
  device_name: string
}

export interface MeResponse {
  profile: Profile
  session: SessionInfo
}

export interface Item {
  id: number
  type: MediaType
  title: string
  year: number | null
  poster: string | null
  backdrop: string | null
  overview: string
  rating: number | null
}

export interface HomeRow {
  id: string
  title: string
  items: Item[]
}

export interface Home {
  hero: Item
  rows: HomeRow[]
}

export interface CastMember {
  name: string
  character: string
}

export interface SeasonSummary {
  number: number
  name: string
  episode_count: number
}

export interface ItemDetail extends Item {
  original_title: string
  runtime_min: number | null
  genres: string[]
  cast: CastMember[]
  seasons?: SeasonSummary[]
}

export interface Episode {
  number: number
  name: string
  overview: string
  still: string | null
  runtime_min: number | null
  air_date: string | null
}

export interface SeasonDetail {
  number: number
  name: string
  episodes: Episode[]
}

export interface ContinueEntry {
  item: Item
  season?: number
  episode?: number
  episode_name?: string
  position_sec: number
  duration_sec: number
  updated_at: string
}

export interface ProgressEntry {
  season: number
  episode: number
  position_sec: number
  duration_sec: number
  completed: boolean
}

export interface ProgressBody {
  id: number
  type: MediaType
  season?: number
  episode?: number
  position_sec: number
  duration_sec: number
}

export type Availability = 'good' | 'medium' | 'low'
export type VersionAudio = 'pt-br' | 'en' | 'multi' | 'unknown'

export interface Version {
  id: string
  quality: '' | '480p' | '720p' | '1080p' | '2160p'
  audio: VersionAudio
  audio_probable: boolean
  size_bytes: number
  availability: Availability
  recommended: boolean
  warning: 'unusual' | null
}

export interface VersionsResponse {
  chosen_id: string | null
  versions: Version[]
}

export interface VersionsQuery {
  type: MediaType
  id: number
  season?: number
  episode?: number
}

export interface ChosenBody {
  type: MediaType
  id: number
  season?: number
  source_id: string
}

export interface PlayRequest {
  type: MediaType
  id: number
  season?: number
  episode?: number
  source_id?: string
  confirm_suspect?: boolean
}

export type PlayState =
  | 'searching'
  | 'connecting'
  | 'preparing'
  | 'ready'
  | 'needs_confirmation'
  | 'failed'

export interface SubtitleTrack {
  id: string
  label: string
  lang: string
  source: 'file' | 'embedded'
  ready: boolean
  progress_pct: number
  url: string | null
}

export interface PlayStatus {
  status: PlayState
  message: string
  notice: string | null
  // Presentes quando status = "ready":
  stream_url?: string
  compat?: boolean
  expires_at?: string | number
  version_id?: string
  position_sec?: number
  duration_sec?: number
  audio_label?: string
  subtitle_tracks?: SubtitleTrack[]
  default_subtitle_id?: string | null
}

export interface AdminProfile {
  id: Id
  username: string
  is_admin: boolean
  created_at: string
  devices: number
}

export interface AdminSession {
  id: Id
  profile_id: Id
  username: string
  device_name: string
  created_at: string
  last_used_at: string
  current: boolean
}

export interface SystemStatus {
  search: 'ok' | 'down'
  streaming: 'ok' | 'down'
  database: 'ok'
}
