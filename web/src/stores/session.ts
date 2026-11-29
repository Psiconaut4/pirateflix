import { reactive } from 'vue'
import type { Id, Prefs, Profile } from '../types'
import { data } from '../data'
import { deviceName } from '../util/device'

interface SessionState {
  ready: boolean
  profile: Profile | null
  sessionId: Id | null
}

export const session = reactive<SessionState>({
  ready: false,
  profile: null,
  sessionId: null,
})

let initPromise: Promise<void> | null = null

/** Descobre se este aparelho já tem login salvo (cookie ou token). Roda uma vez. */
export function initSession(): Promise<void> {
  if (!initPromise) {
    initPromise = (async () => {
      try {
        const r = await data.me()
        session.profile = r.profile
        session.sessionId = r.session.id
      } catch {
        session.profile = null
        session.sessionId = null
      }
      session.ready = true
    })()
  }
  return initPromise
}

export async function doLogin(username: string, password: string): Promise<void> {
  const p = await data.login(username, password, deviceName())
  session.profile = p
  try {
    const r = await data.me()
    session.sessionId = r.session.id
  } catch {
    session.sessionId = null
  }
}

export async function doLogout(): Promise<void> {
  try {
    await data.logout()
  } catch {
    // mesmo com falha de rede, sai deste aparelho
  }
  session.profile = null
  session.sessionId = null
}

/** Sessão derrubada (401) no meio do uso. */
export function expireSession(): void {
  session.profile = null
  session.sessionId = null
}

export async function savePrefs(patch: Partial<Prefs>): Promise<void> {
  if (session.profile) session.profile.prefs = { ...session.profile.prefs, ...patch }
  const p = await data.updatePrefs(patch)
  session.profile = p
}
