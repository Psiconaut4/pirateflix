// Lógica pura de episódios: Anterior/Próximo (cruza temporadas, ignora a
// temporada 0) e escolha do episódio para retomar.
import type { ProgressEntry } from '../types'

export interface SeasonEps {
  number: number
  episodes: number[]
}

export interface EpRef {
  season: number
  episode: number
}

export interface ResumePick {
  season: number
  episode: number
  position_sec: number
  duration_sec: number
  /** true quando há um episódio começado e não concluído. */
  inProgress: boolean
}

function cmp(a: EpRef, b: EpRef): number {
  if (a.season !== b.season) return a.season - b.season
  return a.episode - b.episode
}

/** Remove temporada 0 (especiais) e temporadas vazias; ordena tudo. */
export function normalizeSeasons(seasons: SeasonEps[]): SeasonEps[] {
  const out: SeasonEps[] = []
  for (let i = 0; i < seasons.length; i++) {
    const s = seasons[i]
    if (s.number <= 0 || s.episodes.length === 0) continue
    out.push({ number: s.number, episodes: s.episodes.slice().sort((a, b) => a - b) })
  }
  out.sort((a, b) => a.number - b.number)
  return out
}

/** Monta as temporadas só pela contagem de episódios (1..N). */
export function seasonsFromSummary(
  list: ReadonlyArray<{ number: number; episode_count: number }>,
): SeasonEps[] {
  const out: SeasonEps[] = []
  for (let i = 0; i < list.length; i++) {
    const s = list[i]
    const eps: number[] = []
    for (let e = 1; e <= s.episode_count; e++) eps.push(e)
    out.push({ number: s.number, episodes: eps })
  }
  return normalizeSeasons(out)
}

/** Troca os episódios de uma temporada (por exemplo, pelos números reais vindos da api). */
export function withSeasonEpisodes(
  seasons: SeasonEps[],
  season: number,
  episodes: number[],
): SeasonEps[] {
  const out: SeasonEps[] = []
  let found = false
  for (let i = 0; i < seasons.length; i++) {
    const s = seasons[i]
    if (s.number === season) {
      out.push({ number: season, episodes: episodes.slice() })
      found = true
    } else {
      out.push(s)
    }
  }
  if (!found) out.push({ number: season, episodes: episodes.slice() })
  return normalizeSeasons(out)
}

/**
 * Episódio anterior e próximo. No fim de uma temporada, o próximo é o primeiro
 * da temporada seguinte; no primeiro episódio da série não há anterior e no
 * último não há próximo. Temporada 0 é ignorada (sem anterior/próximo nela).
 */
export function findAdjacent(
  seasons: SeasonEps[],
  cur: EpRef,
): { prev: EpRef | null; next: EpRef | null } {
  if (cur.season <= 0) return { prev: null, next: null }
  const norm = normalizeSeasons(seasons)
  let prev: EpRef | null = null
  let next: EpRef | null = null
  for (let i = 0; i < norm.length; i++) {
    const s = norm[i]
    for (let j = 0; j < s.episodes.length; j++) {
      const ref: EpRef = { season: s.number, episode: s.episodes[j] }
      const c = cmp(ref, cur)
      if (c < 0) {
        prev = ref // a última antes da atual
      } else if (c > 0 && next === null) {
        next = ref // a primeira depois da atual
      }
    }
  }
  return { prev, next }
}

/**
 * Qual episódio abrir: o mais avançado que está em andamento; senão o próximo
 * depois do último concluído; senão o primeiro da série.
 */
export function pickResume(seasons: SeasonEps[], entries: ProgressEntry[]): ResumePick | null {
  const norm = normalizeSeasons(seasons)
  if (norm.length === 0) return null
  const first: ResumePick = {
    season: norm[0].number,
    episode: norm[0].episodes[0],
    position_sec: 0,
    duration_sec: 0,
    inProgress: false,
  }
  let partial: ProgressEntry | null = null
  let done: ProgressEntry | null = null
  for (let i = 0; i < entries.length; i++) {
    const e = entries[i]
    if (e.season <= 0) continue
    const ref: EpRef = { season: e.season, episode: e.episode }
    if (!e.completed && e.position_sec > 0) {
      if (partial === null || cmp(ref, { season: partial.season, episode: partial.episode }) > 0) {
        partial = e
      }
    } else if (e.completed) {
      if (done === null || cmp(ref, { season: done.season, episode: done.episode }) > 0) {
        done = e
      }
    }
  }
  if (partial !== null) {
    return {
      season: partial.season,
      episode: partial.episode,
      position_sec: partial.position_sec,
      duration_sec: partial.duration_sec,
      inProgress: true,
    }
  }
  if (done !== null) {
    const adj = findAdjacent(norm, { season: done.season, episode: done.episode })
    if (adj.next !== null) {
      return {
        season: adj.next.season,
        episode: adj.next.episode,
        position_sec: 0,
        duration_sec: 0,
        inProgress: false,
      }
    }
  }
  return first
}
