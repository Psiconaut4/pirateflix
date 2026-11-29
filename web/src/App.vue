<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import TopMenu from './components/TopMenu.vue'
import ToastHost from './components/ToastHost.vue'

const route = useRoute()
const showMenu = computed(() => route.meta.menu !== false && !route.meta.public)
</script>

<template>
  <div class="app">
    <TopMenu v-if="showMenu" />
    <router-view :key="route.fullPath" />
    <ToastHost />
  </div>
</template>
