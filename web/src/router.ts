import { createRouter, createWebHistory } from 'vue-router'
import { initSession, session } from './stores/session'
import LoginView from './views/LoginView.vue'
import HomeView from './views/HomeView.vue'
import SearchView from './views/SearchView.vue'
import DetailView from './views/DetailView.vue'
import PlayerView from './views/PlayerView.vue'
import SettingsView from './views/SettingsView.vue'

declare module 'vue-router' {
  interface RouteMeta {
    /** Acessível sem login. */
    public?: boolean
    /** false = sem menu superior (player, login). */
    menu?: boolean
  }
}

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', name: 'login', component: LoginView, meta: { public: true, menu: false } },
    { path: '/', name: 'home', component: HomeView },
    { path: '/search', name: 'search', component: SearchView },
    { path: '/title/:type(movie|tv)/:id(\\d+)', name: 'detail', component: DetailView },
    {
      path: '/watch/:type(movie|tv)/:id(\\d+)',
      name: 'watch',
      component: PlayerView,
      meta: { menu: false },
    },
    { path: '/settings', name: 'settings', component: SettingsView },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})

router.beforeEach(async (to) => {
  await initSession()
  if (!to.meta.public && !session.profile) {
    return { name: 'login', query: to.fullPath !== '/' ? { next: to.fullPath } : {} }
  }
  if (to.name === 'login' && session.profile) return { path: '/' }
  return true
})
