// Formatadores de texto (pt-BR). Sem Intl, para funcionar em TVs antigas.

function pad2(n: number): string {
  return n < 10 ? '0' + n : String(n)
}

/** Segundos -> "MM:SS" (ou "H:MM:SS" a partir de 1 hora). */
export function formatTime(totalSec: number): string {
  const safe = isFinite(totalSec) && totalSec > 0 ? totalSec : 0
  const s = Math.floor(safe)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const sec = s % 60
  return h > 0 ? h + ':' + pad2(m) + ':' + pad2(sec) : pad2(m) + ':' + pad2(sec)
}

/** Minutos -> "1 h 52 min", "45 min", "2 h". Vazio se não houver valor. */
export function formatDurationMin(min: number | null | undefined): string {
  if (min === null || min === undefined || !isFinite(min) || min <= 0) return ''
  const total = Math.round(min)
  const h = Math.floor(total / 60)
  const m = total % 60
  if (h > 0 && m > 0) return h + ' h ' + m + ' min'
  if (h > 0) return h + ' h'
  return m + ' min'
}

const UNITS = ['B', 'KB', 'MB', 'GB', 'TB']

/** Bytes -> "2,1 GB", "850 MB" (vírgula decimal). Vazio se não houver valor. */
export function formatBytes(bytes: number): string {
  if (!isFinite(bytes) || bytes <= 0) return ''
  let v = bytes
  let i = 0
  while (v >= 1024 && i < UNITS.length - 1) {
    v = v / 1024
    i++
  }
  const digits = i >= 2 && v < 10 ? 1 : 0
  return v.toFixed(digits).replace('.', ',') + ' ' + UNITS[i]
}

/** Nota -> "7,8". */
export function formatRating(r: number | null | undefined): string {
  if (r === null || r === undefined || !isFinite(r) || r <= 0) return ''
  return r.toFixed(1).replace('.', ',')
}

/** "T2 · E5". */
export function formatSeasonEpisode(season: number, episode: number): string {
  return 'T' + season + ' · E' + episode
}

/** Ajuste de sincronia em ms -> "+0,5 s", "-1,0 s", "0,0 s". */
export function formatOffset(ms: number): string {
  const sec = Math.round(ms / 100) / 10
  const txt = Math.abs(sec).toFixed(1).replace('.', ',')
  if (sec > 0) return '+' + txt + ' s'
  if (sec < 0) return '-' + txt + ' s'
  return '0,0 s'
}

/** Data ISO -> "agora há pouco", "há 5 min", "há 3 h", "há 2 dias". */
export function formatRelative(iso: string, nowMs: number = Date.now()): string {
  const t = Date.parse(iso)
  if (!isFinite(t)) return ''
  const diff = Math.max(0, Math.floor((nowMs - t) / 1000))
  if (diff < 60) return 'agora há pouco'
  if (diff < 3600) return 'há ' + Math.floor(diff / 60) + ' min'
  if (diff < 86400) return 'há ' + Math.floor(diff / 3600) + ' h'
  const d = Math.floor(diff / 86400)
  return d === 1 ? 'há 1 dia' : 'há ' + d + ' dias'
}

/** Fração 0..1 (limitada) de posição/duração. */
export function fraction(position: number, duration: number): number {
  if (!isFinite(position) || !isFinite(duration) || duration <= 0) return 0
  const f = position / duration
  return f < 0 ? 0 : f > 1 ? 1 : f
}
