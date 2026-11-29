// Integração da navegação espacial com o Vue.
import { nextTick, onBeforeUnmount, onMounted } from 'vue'
import type { Ref } from 'vue'
import { focusFirstIn, focusScreen, popTrap, pushBackHandler, pushTrap } from './manager'

/**
 * Armadilha de foco para modais: enquanto montado, as setas só andam dentro de
 * `root`. Ao fechar, devolve o foco ao elemento que estava focado antes.
 */
export function useTrap(root: Ref<HTMLElement | null>, prefer?: string): void {
  let el: HTMLElement | null = null
  let returnTo: HTMLElement | null = null
  onMounted(() => {
    el = root.value
    returnTo = document.activeElement as HTMLElement | null
    if (el) {
      pushTrap(el)
      const target = el
      nextTick(() => {
        focusFirstIn(target, prefer)
      })
    }
  })
  onBeforeUnmount(() => {
    if (el) popTrap(el)
    const back = returnTo
    nextTick(() => {
      if (back && document.body.contains(back)) {
        try {
          back.focus({ preventScroll: true })
        } catch {
          back.focus()
        }
      } else {
        focusScreen()
      }
    })
  })
}

/** Registra um tratador de Voltar enquanto o componente existe. Retorne true se tratou. */
export function useBackHandler(fn: () => boolean): void {
  let off: (() => void) | null = null
  onMounted(() => {
    off = pushBackHandler(fn)
  })
  onBeforeUnmount(() => {
    if (off) off()
    off = null
  })
}

/** Foca a tela depois que os dados carregaram e o DOM foi atualizado. */
export function focusWhenReady(prefer?: string): void {
  nextTick(() => {
    focusScreen(prefer)
  })
}
