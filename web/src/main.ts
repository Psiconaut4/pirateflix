import { createApp } from 'vue'
import App from './App.vue'
import { router } from './router'
import { data } from './data'
import { expireSession, session } from './stores/session'
import { installNav, setScreen } from './nav/manager'
import { isTouchDevice } from './util/device'
import './styles.css'

// Em aparelhos de toque, o anel de foco do D-pad só aparece depois de uma tecla de seta.
if (isTouchDevice()) document.documentElement.classList.add('pointer-mode')

// 401 no meio do uso: volta para o login.
data.setUnauthorizedHandler(() => {
  // Na checagem inicial, quem redireciona é o guard do router.
  if (!session.ready) return
  expireSession()
  const cur = router.currentRoute.value
  if (cur.name !== 'login') {
    router.replace({ name: 'login', query: cur.fullPath !== '/' ? { next: cur.fullPath } : {} })
  }
})

// "Voltar" sem nada a fechar: volta uma tela (ou vai ao início).
installNav({
  backFallback: () => {
    const cur = router.currentRoute.value
    if (cur.name === 'login' || cur.name === 'home') return
    const st = window.history.state as { back?: string | null } | null
    if (st && st.back) router.back()
    else router.replace('/')
  },
})

// Memória do foco: ao voltar (popstate) a tela lembra o último item focado.
let popped = false
window.addEventListener('popstate', () => {
  popped = true
})
router.afterEach((to) => {
  setScreen(to.fullPath, popped)
  popped = false
})

createApp(App).use(router).mount('#app')
