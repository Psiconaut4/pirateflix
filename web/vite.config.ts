import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import legacy from '@vitejs/plugin-legacy'

// nginx local do docker compose (porta publicada no host): serve /api, /stream e /subs.
const stack = 'http://127.0.0.1:18000'

export default defineConfig({
  plugins: [
    vue(),
    // Alvo conservador para Smart TV genérica (navegadores antigos): gera um
    // pacote moderno (Chrome 64+) e um pacote legado com polyfills (Chrome 56+).
    legacy({
      targets: ['chrome >= 56', 'safari >= 11', 'ios >= 11', 'edge >= 79', 'firefox >= 60'],
      modernTargets: ['chrome >= 64', 'safari >= 12', 'edge >= 79', 'firefox >= 67'],
    }),
  ],
  build: {
    cssTarget: 'chrome61',
    sourcemap: false,
  },
  server: {
    host: true,
    port: 5173,
    proxy: {
      '/api': { target: stack, changeOrigin: false },
      '/stream': { target: stack, changeOrigin: false },
      '/subs': { target: stack, changeOrigin: false },
    },
  },
})
