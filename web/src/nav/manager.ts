// Navegação espacial própria (D-pad). Sem bibliotecas.
//
// Marcações no HTML:
//   data-focusable          elemento que recebe foco (botões, cartões, campos)
//   data-focus-id="x"       id estável para lembrar o foco ao voltar para a tela
//   data-autofocus          foco inicial preferido da tela/modal
//   data-nav-region="nome"  grupo de elementos (fileira, grade, lista, menu, modal)
//   data-nav-axis="h|v"     o grupo só anda nesse eixo por dentro (h = horizontal)
//   data-nav-exit="up down" direções em que dá para sair do grupo (padrão: "up down")
//   data-nav-remember       ao entrar no grupo vindo de fora, volta ao último item focado nele
//   data-scroll-x / -y      contêiner de rolagem que deve manter o item focado visível
//   data-scroll-block       bloco (ex.: fileira com título) que deve ficar visível junto com o item
//   data-scroll-top         ao focar aqui, a página rola ao topo
//   data-nav-skip           ignorado pela navegação
import { pickNext, scrollDelta } from './geometry'
import type { Candidate, Direction, Rect } from './geometry'
import { isArrow, mapKey } from './keys'

const FOCUSABLE = '[data-focusable]'
/** Margem de segurança (fração da janela) ao rolar. */
const SAFE_MARGIN = 0.05

let installed = false
let screenKey = ''
const screenMemory: { [key: string]: string } = {}
const regionMemory = new WeakMap<Element, HTMLElement>()
const traps: HTMLElement[] = []
const backHandlers: Array<() => boolean> = []
let backFallback: (() => void) | null = null

function toRect(el: Element): Rect {
  const r = el.getBoundingClientRect()
  return { left: r.left, top: r.top, right: r.right, bottom: r.bottom }
}

function isUsable(el: HTMLElement): boolean {
  if (el.hasAttribute('data-nav-skip')) return false
  if ((el as HTMLButtonElement).disabled === true) return false
  if (el.getAttribute('aria-disabled') === 'true') return false
  const r = el.getBoundingClientRect()
  return r.width > 0 && r.height > 0
}

function scopeRoot(): HTMLElement {
  return traps.length > 0 ? traps[traps.length - 1] : document.body
}

function focusablesIn(root: HTMLElement): HTMLElement[] {
  const list = root.querySelectorAll<HTMLElement>(FOCUSABLE)
  const out: HTMLElement[] = []
  for (let i = 0; i < list.length; i++) {
    if (isUsable(list[i])) out.push(list[i])
  }
  return out
}

function regionOf(el: HTMLElement): HTMLElement | null {
  return el.closest<HTMLElement>('[data-nav-region]')
}

function insideAllowed(region: HTMLElement | null, dir: Direction): boolean {
  if (!region) return true
  const axis = region.getAttribute('data-nav-axis')
  if (axis === 'h') return dir === 'left' || dir === 'right'
  if (axis === 'v') return dir === 'up' || dir === 'down'
  return true
}

function exitAllowed(region: HTMLElement | null, dir: Direction): boolean {
  if (!region) return true
  const attr = region.getAttribute('data-nav-exit')
  const list = attr !== null ? attr : 'up down'
  return (' ' + list + ' ').indexOf(' ' + dir + ' ') >= 0
}

// ---------------------------------------------------------------------------
// Rolagem

function scrollContainer(box: HTMLElement, el: HTMLElement): void {
  const cr = box.getBoundingClientRect()
  const er = el.getBoundingClientRect()
  if (box.hasAttribute('data-scroll-x')) {
    const d = scrollDelta(er.left, er.right, cr.left, cr.right, cr.width * SAFE_MARGIN)
    if (d !== 0) box.scrollLeft += d
  }
  if (box.hasAttribute('data-scroll-y')) {
    const d = scrollDelta(er.top, er.bottom, cr.top, cr.bottom, cr.height * SAFE_MARGIN)
    if (d !== 0) box.scrollTop += d
  }
}

function scrollWindow(el: HTMLElement): void {
  if (traps.length > 0) return
  const vh = window.innerHeight || document.documentElement.clientHeight
  if (el.closest('[data-scroll-top]')) {
    window.scrollTo(0, 0)
    return
  }
  const er = el.getBoundingClientRect()
  let top = er.top
  let bottom = er.bottom
  const block = el.closest<HTMLElement>('[data-scroll-block]')
  if (block) {
    const br = block.getBoundingClientRect()
    if (br.height <= vh * 0.9) {
      top = br.top
      bottom = br.bottom
    }
  }
  const dy = scrollDelta(top, bottom, 0, vh, vh * SAFE_MARGIN)
  if (dy !== 0) window.scrollBy(0, dy)
}

export function ensureVisible(el: HTMLElement): void {
  let p: HTMLElement | null = el.parentElement
  while (p && p !== document.body && p !== document.documentElement) {
    if (p.hasAttribute('data-scroll-x') || p.hasAttribute('data-scroll-y')) scrollContainer(p, el)
    p = p.parentElement
  }
  scrollWindow(el)
}

// ---------------------------------------------------------------------------
// Foco

export function focusEl(el: HTMLElement): void {
  try {
    el.focus({ preventScroll: true })
  } catch {
    el.focus()
  }
  ensureVisible(el)
}

export function focusFirstIn(root: HTMLElement, prefer?: string): boolean {
  if (prefer) {
    const p = root.querySelector<HTMLElement>(prefer)
    if (p && isUsable(p)) {
      focusEl(p)
      return true
    }
  }
  const auto = root.querySelector<HTMLElement>('[data-autofocus]')
  if (auto && isUsable(auto)) {
    focusEl(auto)
    return true
  }
  const all = focusablesIn(root)
  if (all.length === 0) return false
  let pick = all[0]
  if (root === document.body) {
    // Na tela, prefere o conteúdo ao menu superior.
    for (let i = 0; i < all.length; i++) {
      if (!all[i].closest('[data-nav-region="menu"]')) {
        pick = all[i]
        break
      }
    }
  }
  focusEl(pick)
  return true
}

/** Foca um elemento pelo seletor, dentro do escopo atual (tela ou modal). */
export function focusSelector(selector: string): boolean {
  const el = scopeRoot().querySelector<HTMLElement>(selector)
  if (el && isUsable(el)) {
    focusEl(el)
    return true
  }
  return false
}

/** Foco inicial de uma tela: memória do foco (ao voltar), senão `prefer`, senão o primeiro. */
export function focusScreen(prefer?: string): boolean {
  const root = scopeRoot()
  const id = screenKey ? screenMemory[screenKey] : undefined
  if (id) {
    const el = root.querySelector<HTMLElement>('[data-focus-id="' + id.replace(/"/g, '\\"') + '"]')
    if (el && isUsable(el)) {
      focusEl(el)
      return true
    }
  }
  return focusFirstIn(root, prefer)
}

/** Chamado a cada troca de rota. `restore=false` (entrada nova) esquece o foco lembrado. */
export function setScreen(key: string, restore: boolean): void {
  screenKey = key
  if (!restore) delete screenMemory[key]
}

export function move(dir: Direction): boolean {
  const root = scopeRoot()
  const all = focusablesIn(root)
  if (all.length === 0) return false
  const active = document.activeElement as HTMLElement | null
  if (!active || all.indexOf(active) < 0) return focusFirstIn(root)

  const region = regionOf(active)
  const fromRect = toRect(active)
  const inside: Array<Candidate<HTMLElement>> = []
  const outside: Array<Candidate<HTMLElement>> = []
  for (let i = 0; i < all.length; i++) {
    const el = all[i]
    if (el === active) continue
    const c: Candidate<HTMLElement> = { item: el, rect: toRect(el) }
    if (regionOf(el) === region) inside.push(c)
    else outside.push(c)
  }

  let target: HTMLElement | null = null
  if (insideAllowed(region, dir)) {
    const n = pickNext(fromRect, inside, dir)
    if (n) target = n.item
  }
  if (!target && exitAllowed(region, dir)) {
    const n = pickNext(fromRect, outside, dir)
    if (n) {
      target = n.item
      const tr = regionOf(target)
      if (tr && tr.hasAttribute('data-nav-remember')) {
        const last = regionMemory.get(tr)
        if (last && root.contains(last) && isUsable(last)) target = last
      }
    }
  }
  if (target) {
    focusEl(target)
    return true
  }
  return false
}

// ---------------------------------------------------------------------------
// Voltar, armadilhas de foco (modais)

export function pushTrap(root: HTMLElement): void {
  traps.push(root)
}

export function popTrap(root: HTMLElement): void {
  const i = traps.lastIndexOf(root)
  if (i >= 0) traps.splice(i, 1)
}

/** Registra um tratador de "Voltar". Devolve a função que o remove. O mais novo é consultado primeiro. */
export function pushBackHandler(fn: () => boolean): () => void {
  backHandlers.push(fn)
  return () => {
    const i = backHandlers.lastIndexOf(fn)
    if (i >= 0) backHandlers.splice(i, 1)
  }
}

export function goBack(): void {
  for (let i = backHandlers.length - 1; i >= 0; i--) {
    if (backHandlers[i]()) return
  }
  if (backFallback) backFallback()
}

// ---------------------------------------------------------------------------
// Eventos globais

function onKeyDown(e: KeyboardEvent): void {
  if (e.defaultPrevented) return
  if (e.ctrlKey || e.altKey || e.metaKey) return
  const k = mapKey(e)
  if (k === null) return
  const t = e.target as HTMLElement | null
  const tag = t && t.tagName ? t.tagName : ''
  const isText = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT'
  document.documentElement.classList.remove('pointer-mode')

  if (isArrow(k)) {
    if (isText && (k === 'left' || k === 'right')) {
      // Deixa o cursor andar dentro do texto; só sai do campo nas bordas.
      const inp = t as HTMLInputElement
      const start = inp.selectionStart
      const end = inp.selectionEnd
      if (typeof start === 'number' && typeof end === 'number') {
        const atEdge = k === 'left' ? start === 0 && end === 0 : start === inp.value.length
        if (!atEdge) return
      }
    }
    e.preventDefault()
    move(k)
    return
  }

  if (k === 'ok') {
    if (isText) return
    e.preventDefault()
    if (e.repeat) return
    const act = document.activeElement as HTMLElement | null
    if (act && act.hasAttribute && act.hasAttribute('data-focusable')) act.click()
    else focusFirstIn(scopeRoot())
    return
  }

  if (k === 'back') {
    // Backspace dentro de um campo de texto apaga; não volta.
    if (isText && (e.keyCode === 8 || e.key === 'Backspace')) return
    e.preventDefault()
    goBack()
  }
}

function onFocusIn(e: FocusEvent): void {
  const el = e.target as HTMLElement | null
  if (!el || !el.hasAttribute || !el.hasAttribute('data-focusable')) return
  const region = regionOf(el)
  if (region) regionMemory.set(region, el)
  if (traps.length === 0 && screenKey) {
    const id = el.getAttribute('data-focus-id')
    const isMenu = region !== null && region.getAttribute('data-nav-region') === 'menu'
    if (id && !isMenu) screenMemory[screenKey] = id
  }
}

function onPointer(): void {
  document.documentElement.classList.add('pointer-mode')
}

export function installNav(opts: { backFallback?: () => void } = {}): void {
  if (installed) return
  installed = true
  backFallback = opts.backFallback || null
  document.addEventListener('keydown', onKeyDown)
  document.addEventListener('focusin', onFocusIn)
  document.addEventListener('mousedown', onPointer)
  document.addEventListener('touchstart', onPointer, { passive: true })
}
