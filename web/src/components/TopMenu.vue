<script setup lang="ts">
import { useRoute, useRouter } from 'vue-router'
import Icon from './Icon.vue'
import type { IconName } from './iconNames'

interface Entry {
  name: string
  label: string
  icon: IconName
  to: string
}

const entries: Entry[] = [
  { name: 'home', label: 'Início', icon: 'home', to: '/' },
  { name: 'search', label: 'Busca', icon: 'search', to: '/search' },
  { name: 'settings', label: 'Configurações', icon: 'settings', to: '/settings' },
]

const route = useRoute()
const router = useRouter()

function go(e: Entry): void {
  if (route.name !== e.name) router.push(e.to)
  else window.scrollTo(0, 0)
}
</script>

<template>
  <header class="topbar" data-scroll-top>
    <span class="brand">Pirateflix</span>
    <nav class="topnav" data-nav-region="menu" data-nav-axis="h" aria-label="Menu principal">
      <button
        v-for="e in entries"
        :key="e.name"
        type="button"
        data-focusable
        class="focusable btn btn-ghost topnav-item"
        :class="{ 'is-current': route.name === e.name }"
        :data-focus-id="'menu-' + e.name"
        @click="go(e)"
      >
        <Icon :name="e.icon" />
        <span class="topnav-label">{{ e.label }}</span>
      </button>
    </nav>
  </header>
</template>
