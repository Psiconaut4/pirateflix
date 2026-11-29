/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,ts}'],
  // TV genérica: sem `aspect-ratio` (use as classes .ratio-* com padding-bottom).
  // Obs.: não use `inset-*` nem `gap-*` em flex; prefira top/left/right/bottom,
  // space-x/space-y e margens. `gap` só em grid (classes .grid-gap-*).
  corePlugins: {
    aspectRatio: false,
  },
  theme: {
    extend: {
      colors: {
        bg: 'var(--c-bg)',
        surface: 'var(--c-surface)',
        elev: 'var(--c-elev)',
        ink: 'var(--c-text)',
        soft: 'var(--c-soft)',
        accent: 'var(--c-accent)',
        'on-accent': 'var(--c-on-accent)',
        ring: 'var(--c-ring)',
        ok: 'var(--c-ok)',
        danger: 'var(--c-error)',
      },
    },
  },
  plugins: [],
}
