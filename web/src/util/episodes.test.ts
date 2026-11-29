import { describe, expect, it } from 'vitest'
import { findAdjacent, normalizeSeasons, pickResume, seasonsFromSummary, withSeasonEpisodes } from './episodes'
import type { ProgressEntry } from '../types'

const seasons = seasonsFromSummary([
  { number: 0, episode_count: 3 }, // especiais: ignorados
  { number: 1, episode_count: 3 },
  { number: 2, episode_count: 2 },
  { number: 3, episode_count: 0 }, // vazia: ignorada
  { number: 4, episode_count: 2 },
])

describe('normalizeSeasons', () => {
  it('remove temporada 0 e temporadas vazias', () => {
    expect(seasons.map((s) => s.number)).toEqual([1, 2, 4])
  })
  it('ordena temporadas e episódios', () => {
    const n = normalizeSeasons([
      { number: 2, episodes: [3, 1, 2] },
      { number: 1, episodes: [1] },
    ])
    expect(n[0].number).toBe(1)
    expect(n[1].episodes).toEqual([1, 2, 3])
  })
})

describe('findAdjacent', () => {
  it('no meio da temporada', () => {
    expect(findAdjacent(seasons, { season: 1, episode: 2 })).toEqual({
      prev: { season: 1, episode: 1 },
      next: { season: 1, episode: 3 },
    })
  })
  it('primeiro episódio da série: sem anterior', () => {
    const r = findAdjacent(seasons, { season: 1, episode: 1 })
    expect(r.prev).toBeNull()
    expect(r.next).toEqual({ season: 1, episode: 2 })
  })
  it('fim da temporada vai para a seguinte', () => {
    const r = findAdjacent(seasons, { season: 1, episode: 3 })
    expect(r.next).toEqual({ season: 2, episode: 1 })
  })
  it('início da temporada volta ao último da anterior', () => {
    const r = findAdjacent(seasons, { season: 2, episode: 1 })
    expect(r.prev).toEqual({ season: 1, episode: 3 })
  })
  it('pula temporada vazia', () => {
    const r = findAdjacent(seasons, { season: 2, episode: 2 })
    expect(r.next).toEqual({ season: 4, episode: 1 })
    const b = findAdjacent(seasons, { season: 4, episode: 1 })
    expect(b.prev).toEqual({ season: 2, episode: 2 })
  })
  it('último episódio da série: sem próximo', () => {
    const r = findAdjacent(seasons, { season: 4, episode: 2 })
    expect(r.next).toBeNull()
    expect(r.prev).toEqual({ season: 4, episode: 1 })
  })
  it('especial (temporada 0) não tem anterior nem próximo', () => {
    expect(findAdjacent(seasons, { season: 0, episode: 1 })).toEqual({ prev: null, next: null })
  })
  it('episódio com numeração não contígua', () => {
    const s = withSeasonEpisodes(seasons, 1, [1, 2, 5])
    expect(findAdjacent(s, { season: 1, episode: 2 }).next).toEqual({ season: 1, episode: 5 })
  })
})

function entry(season: number, episode: number, pos: number, completed: boolean): ProgressEntry {
  return { season, episode, position_sec: pos, duration_sec: 3000, completed }
}

describe('pickResume', () => {
  it('sem progresso: primeiro episódio', () => {
    const r = pickResume(seasons, [])
    expect(r).toMatchObject({ season: 1, episode: 1, inProgress: false })
  })
  it('episódio em andamento', () => {
    const r = pickResume(seasons, [entry(1, 1, 3000, true), entry(1, 2, 600, false)])
    expect(r).toMatchObject({ season: 1, episode: 2, position_sec: 600, inProgress: true })
  })
  it('escolhe o mais avançado entre os em andamento', () => {
    const r = pickResume(seasons, [entry(1, 2, 100, false), entry(2, 1, 50, false)])
    expect(r).toMatchObject({ season: 2, episode: 1 })
  })
  it('só concluídos: próximo depois do último concluído (cruza temporada)', () => {
    const r = pickResume(seasons, [entry(1, 1, 3000, true), entry(1, 3, 3000, true)])
    expect(r).toMatchObject({ season: 2, episode: 1, position_sec: 0, inProgress: false })
  })
  it('tudo concluído: volta ao primeiro', () => {
    const r = pickResume(seasons, [entry(4, 2, 3000, true)])
    expect(r).toMatchObject({ season: 1, episode: 1, inProgress: false })
  })
  it('sem temporadas: nulo', () => {
    expect(pickResume([], [])).toBeNull()
  })
})
