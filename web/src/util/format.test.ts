import { describe, expect, it } from 'vitest'
import {
  formatBytes,
  formatDurationMin,
  formatOffset,
  formatRelative,
  formatSeasonEpisode,
  formatTime,
  fraction,
} from './format'

describe('formatTime', () => {
  it('formata minutos e segundos', () => {
    expect(formatTime(0)).toBe('00:00')
    expect(formatTime(5)).toBe('00:05')
    expect(formatTime(42 * 60 + 10)).toBe('42:10')
  })
  it('usa horas a partir de 3600 s', () => {
    expect(formatTime(3600)).toBe('1:00:00')
    expect(formatTime(3600 + 62)).toBe('1:01:02')
  })
  it('trata valores inválidos como zero', () => {
    expect(formatTime(NaN)).toBe('00:00')
    expect(formatTime(-4)).toBe('00:00')
    expect(formatTime(Infinity)).toBe('00:00')
  })
})

describe('formatDurationMin', () => {
  it('formata horas e minutos', () => {
    expect(formatDurationMin(112)).toBe('1 h 52 min')
    expect(formatDurationMin(45)).toBe('45 min')
    expect(formatDurationMin(120)).toBe('2 h')
  })
  it('vazio sem valor', () => {
    expect(formatDurationMin(null)).toBe('')
    expect(formatDurationMin(0)).toBe('')
  })
})

describe('formatBytes', () => {
  it('usa vírgula decimal e uma casa abaixo de 10', () => {
    expect(formatBytes(2254857830)).toBe('2,1 GB')
  })
  it('sem casas a partir de 10', () => {
    expect(formatBytes(850 * 1024 * 1024)).toBe('850 MB')
    expect(formatBytes(12 * 1024 * 1024 * 1024)).toBe('12 GB')
  })
  it('vazio sem valor', () => {
    expect(formatBytes(0)).toBe('')
    expect(formatBytes(NaN)).toBe('')
  })
})

describe('formatSeasonEpisode', () => {
  it('monta T2 · E5', () => {
    expect(formatSeasonEpisode(2, 5)).toBe('T2 · E5')
  })
})

describe('formatOffset', () => {
  it('mostra sinal e vírgula', () => {
    expect(formatOffset(500)).toBe('+0,5 s')
    expect(formatOffset(-1000)).toBe('-1,0 s')
    expect(formatOffset(0)).toBe('0,0 s')
  })
})

describe('formatRelative', () => {
  const now = Date.parse('2026-11-29T12:00:00Z')
  it('escolhe a unidade certa', () => {
    expect(formatRelative('2026-11-29T11:59:30Z', now)).toBe('agora há pouco')
    expect(formatRelative('2026-11-29T11:55:00Z', now)).toBe('há 5 min')
    expect(formatRelative('2026-11-29T09:00:00Z', now)).toBe('há 3 h')
    expect(formatRelative('2026-11-28T11:00:00Z', now)).toBe('há 1 dia')
    expect(formatRelative('2026-11-26T12:00:00Z', now)).toBe('há 3 dias')
  })
  it('data inválida vira vazio', () => {
    expect(formatRelative('x', now)).toBe('')
  })
})

describe('fraction', () => {
  it('limita entre 0 e 1', () => {
    expect(fraction(50, 100)).toBe(0.5)
    expect(fraction(150, 100)).toBe(1)
    expect(fraction(-1, 100)).toBe(0)
    expect(fraction(10, 0)).toBe(0)
  })
})
