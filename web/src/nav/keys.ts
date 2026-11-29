// Mapeia teclas do teclado e de controles remotos de TV.
// `KeyboardEvent.key` não existe em TVs antigas, então keyCode vem primeiro.

export type NavKey =
  | 'left'
  | 'right'
  | 'up'
  | 'down'
  | 'ok'
  | 'back'
  | 'playpause'
  | 'play'
  | 'pause'
  | 'forward'
  | 'rewind'

const BY_CODE: { [code: number]: NavKey } = {
  37: 'left',
  38: 'up',
  39: 'right',
  40: 'down',
  13: 'ok', // Enter / OK
  32: 'ok', // Espaço
  27: 'back', // Esc
  8: 'back', // Backspace
  10009: 'back', // Samsung (Tizen) Voltar
  461: 'back', // LG (webOS) Voltar
  415: 'play',
  19: 'pause',
  179: 'playpause',
  10252: 'playpause', // Samsung MediaPlayPause
  417: 'forward', // avanço rápido
  412: 'rewind', // retrocesso
}

const BY_KEY: { [key: string]: NavKey } = {
  ArrowLeft: 'left',
  Left: 'left',
  ArrowRight: 'right',
  Right: 'right',
  ArrowUp: 'up',
  Up: 'up',
  ArrowDown: 'down',
  Down: 'down',
  Enter: 'ok',
  ' ': 'ok',
  Spacebar: 'ok',
  Escape: 'back',
  Esc: 'back',
  Backspace: 'back',
  GoBack: 'back',
  BrowserBack: 'back',
  XF86Back: 'back',
  MediaPlayPause: 'playpause',
  MediaPlay: 'play',
  MediaPause: 'pause',
  MediaFastForward: 'forward',
  MediaRewind: 'rewind',
}

export interface KeyLike {
  keyCode?: number
  which?: number
  key?: string
}

export function mapKey(e: KeyLike): NavKey | null {
  const code = e.keyCode || e.which || 0
  if (code && Object.prototype.hasOwnProperty.call(BY_CODE, code)) return BY_CODE[code]
  if (e.key && Object.prototype.hasOwnProperty.call(BY_KEY, e.key)) return BY_KEY[e.key]
  return null
}

export function isArrow(k: NavKey | null): k is 'left' | 'right' | 'up' | 'down' {
  return k === 'left' || k === 'right' || k === 'up' || k === 'down'
}
