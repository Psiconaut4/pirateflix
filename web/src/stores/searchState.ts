import type { MediaType } from '../types'

// Guarda a busca ao sair da tela (por exemplo, ao abrir um título e voltar).
export const searchState: { query: string; filter: 'all' | MediaType } = {
  query: '',
  filter: 'all',
}
