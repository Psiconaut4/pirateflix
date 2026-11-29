// Navegação espacial: matemática pura (sem DOM), testável.

export type Direction = 'left' | 'right' | 'up' | 'down'

export interface Rect {
  left: number
  top: number
  right: number
  bottom: number
}

export interface Candidate<T> {
  item: T
  rect: Rect
}

const EPS = 0.5
/** Peso da distância entre as faixas (sem sobreposição) no eixo perpendicular. */
const ORTH_GAP_WEIGHT = 6
/** Peso do desalinhamento dos centros no eixo perpendicular. */
const ORTH_CENTER_WEIGHT = 0.5
/** Peso (pequeno) da distância entre centros quando os retângulos já se sobrepõem no eixo principal. */
const OVERLAP_CENTER_WEIGHT = 0.1

function centerX(r: Rect): number {
  return (r.left + r.right) / 2
}

function centerY(r: Rect): number {
  return (r.top + r.bottom) / 2
}

/**
 * Escolhe o próximo elemento na direção pedida. Só considera candidatos cujo
 * centro está "à frente" do atual. Pontuação menor é melhor: distância entre as
 * bordas voltadas uma para a outra + penalidade por desalinhamento. Em empate
 * vale o primeiro da lista (ordem do DOM).
 */
export function pickNext<T>(
  from: Rect,
  candidates: ReadonlyArray<Candidate<T>>,
  dir: Direction,
): Candidate<T> | null {
  const horizontal = dir === 'left' || dir === 'right'
  const sign = dir === 'right' || dir === 'down' ? 1 : -1
  const fromMain = horizontal ? centerX(from) : centerY(from)
  const fromOrth = horizontal ? centerY(from) : centerX(from)
  const fromOrthStart = horizontal ? from.top : from.left
  const fromOrthEnd = horizontal ? from.bottom : from.right

  let best: Candidate<T> | null = null
  let bestScore = Infinity

  for (let i = 0; i < candidates.length; i++) {
    const c = candidates[i]
    const r = c.rect
    const candMain = horizontal ? centerX(r) : centerY(r)
    if ((candMain - fromMain) * sign <= EPS) continue

    let gap: number
    if (dir === 'right') gap = r.left - from.right
    else if (dir === 'left') gap = from.left - r.right
    else if (dir === 'down') gap = r.top - from.bottom
    else gap = from.top - r.bottom

    const candOrth = horizontal ? centerY(r) : centerX(r)
    const candOrthStart = horizontal ? r.top : r.left
    const candOrthEnd = horizontal ? r.bottom : r.right

    const orthGap = Math.max(0, candOrthStart - fromOrthEnd, fromOrthStart - candOrthEnd)
    const orthCenter = Math.abs(candOrth - fromOrth)

    let score = (gap > 0 ? gap : 0) + orthGap * ORTH_GAP_WEIGHT + orthCenter * ORTH_CENTER_WEIGHT
    if (gap <= 0) score += Math.abs(candMain - fromMain) * OVERLAP_CENTER_WEIGHT

    if (score < bestScore) {
      bestScore = score
      best = c
    }
  }
  return best
}

/**
 * Quanto rolar para um intervalo [start, end] ficar dentro da janela
 * [viewStart, viewEnd] respeitando a margem de segurança. Devolve o deslocamento
 * a somar ao scroll (negativo = para trás). Se o item é maior que a janela útil,
 * alinha o início.
 */
export function scrollDelta(
  start: number,
  end: number,
  viewStart: number,
  viewEnd: number,
  margin: number,
): number {
  const minStart = viewStart + margin
  const maxEnd = viewEnd - margin
  if (end - start > maxEnd - minStart) return start - minStart
  if (start < minStart) return start - minStart
  if (end > maxEnd) return end - maxEnd
  return 0
}
