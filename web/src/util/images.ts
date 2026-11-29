// Monta URLs de imagem do TMDB no tamanho certo para cada uso.
// Miniaturas de episódio: w185 · pôsteres: w342 · backdrops: w780 (celular) / w1280 (TV).

export type ImageSize = 'w185' | 'w342' | 'w500' | 'w780' | 'w1280'

const BASE = 'https://image.tmdb.org/t/p/'

export function imageUrl(path: string | null | undefined, size: ImageSize): string | null {
  if (!path) return null
  // Imagens geradas localmente (modo demonstração) ou já completas.
  if (path.indexOf('data:') === 0 || path.indexOf('blob:') === 0 || path.indexOf('http') === 0) {
    return path
  }
  return BASE + size + (path.charAt(0) === '/' ? '' : '/') + path
}

/** Tamanho de backdrop conforme a largura da tela. */
export function backdropSize(): ImageSize {
  return typeof window !== 'undefined' && window.innerWidth <= 800 ? 'w780' : 'w1280'
}
