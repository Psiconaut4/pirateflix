import { defineConfig } from 'vitest/config'

// Só lógica pura (navegação espacial, formatadores, episódios): não precisa de DOM.
export default defineConfig({
  test: {
    environment: 'node',
    include: ['src/**/*.test.ts'],
  },
})
