// Detecção simples do tipo de aparelho (só para o apelido do login e o teclado).

export type DeviceName = 'TV' | 'Celular' | 'Tablet' | 'Computador'

const TV_RE =
  /smart-?tv|tizen|web0s|webos|netcast|hbbtv|googletv|android tv|aftb|bravia|viera|appletv|crkey|roku|vidaa|philipstv|opera tv|large screen|sky_?glass/i

function ua(): string {
  return typeof navigator !== 'undefined' ? navigator.userAgent || '' : ''
}

export function deviceName(): DeviceName {
  const u = ua()
  if (TV_RE.test(u)) return 'TV'
  if (/ipad|tablet/i.test(u) || (/android/i.test(u) && !/mobile/i.test(u))) return 'Tablet'
  if (/iphone|ipod|android.*mobile|mobile/i.test(u)) return 'Celular'
  return 'Computador'
}

export function isTouchDevice(): boolean {
  if (typeof window === 'undefined') return false
  return 'ontouchstart' in window || (navigator.maxTouchPoints || 0) > 0
}

/**
 * true: campos de texto nativos (teclado do aparelho), usado em celular/tablet.
 * false: campos "de mentira" + teclado na tela navegável por D-pad (TV e computador).
 * Dá para forçar com ?kb=native ou ?kb=screen (útil para testar).
 */
export function useNativeKeyboard(): boolean {
  try {
    const q = new URLSearchParams(window.location.search).get('kb')
    if (q === 'native') return true
    if (q === 'screen') return false
  } catch {
    // ignora
  }
  if (deviceName() === 'TV') return false
  if (isTouchDevice()) return true
  // Computador com mouse e teclado físico: campo nativo (dá para clicar e digitar normalmente).
  // TV de navegador desconhecido costuma não declarar "hover + ponteiro fino", então fica com o teclado na tela.
  return hasMouse()
}

function hasMouse(): boolean {
  try {
    return typeof window.matchMedia === 'function' && window.matchMedia('(hover: hover) and (pointer: fine)').matches
  } catch {
    return false
  }
}
