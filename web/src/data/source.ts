// Interface única de dados do frontend. Duas implementações:
//   - HttpSource (http.ts): contrato HTTP da seção 12 do plan.md.
//   - MockSource (mock.ts): catálogo fictício local, para o protótipo.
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

export interface DataSource {
  /** true quando os dados são fictícios (modo demonstração). */
  readonly isMock: boolean

  // Autenticação e conta
  login(username: string, password: string, deviceName: string): Promise<Profile>
  logout(): Promise<void>
  me(): Promise<MeResponse>
  updatePrefs(prefs: Partial<Prefs>): Promise<Profile>
  changePassword(current: string, next: string): Promise<void>
  /** Chamado quando uma resposta 401 chega no meio da sessão. */
  setUnauthorizedHandler(fn: () => void): void

  // Administração
  adminProfiles(): Promise<AdminProfile[]>
  adminCreateProfile(username: string, password: string, isAdmin: boolean): Promise<AdminProfile>
  adminDeleteProfile(id: Id): Promise<void>
  adminResetPassword(id: Id, password: string): Promise<void>
  adminSessions(): Promise<AdminSession[]>
  adminRevokeSession(id: Id): Promise<void>
  adminRevokeProfileSessions(profileId: Id): Promise<void>

  // Catálogo
  home(): Promise<Home>
  search(q: string, type: 'all' | MediaType): Promise<Item[]>
  detail(type: MediaType, id: number): Promise<ItemDetail>
  season(id: number, n: number): Promise<SeasonDetail>

  // Minha lista e progresso
  getList(): Promise<Item[]>
  addToList(type: MediaType, id: number): Promise<void>
  removeFromList(type: MediaType, id: number): Promise<void>
  saveProgress(body: ProgressBody, opts?: { keepalive?: boolean }): Promise<void>
  continueWatching(): Promise<ContinueEntry[]>
  titleProgress(type: MediaType, id: number): Promise<ProgressEntry[]>
  clearHistory(): Promise<void>

  // Versões e reprodução
  versions(q: VersionsQuery): Promise<VersionsResponse>
  setChosen(body: ChosenBody): Promise<void>
  clearChosen(type: MediaType, id: number, season?: number): Promise<void>
  startPlay(body: PlayRequest): Promise<string>
  playStatus(playId: string): Promise<PlayStatus>
  prepareSubtitle(playId: string, trackId: string): Promise<void>
  endPlay(playId: string): Promise<void>
  getSubtitleOffset(type: MediaType, id: number, season?: number, episode?: number): Promise<number>
  setSubtitleOffset(
    type: MediaType,
    id: number,
    season: number | undefined,
    episode: number | undefined,
    offsetMs: number,
  ): Promise<number>
  /** URL final de uma legenda, já com o ajuste de sincronia aplicado. */
  subtitleUrl(url: string, offsetMs: number): string

  // Estado do sistema
  status(): Promise<SystemStatus>
}
