// Escolhe a fonte de dados: MOCK (demonstração) ou HTTP (api real).
// Mock: VITE_MOCK=1 no ambiente, ou ?mock=1 na URL (fica salvo; ?mock=0 desliga).
import type { DataSource } from './source'
import { httpSource } from './http'
import { mockSource } from './mock'
import { getItem, removeItem, setItem } from '../util/storage'

const FLAG = 'pf_mock'

function detectMock(): boolean {
  try {
    const q = new URLSearchParams(window.location.search).get('mock')
    if (q === '1') {
      setItem(FLAG, '1')
      return true
    }
    if (q === '0') {
      removeItem(FLAG)
      return false
    }
  } catch {
    // ignora
  }
  if (getItem(FLAG) === '1') return true
  return import.meta.env.VITE_MOCK === '1'
}

export const IS_MOCK: boolean = detectMock()

export const data: DataSource = IS_MOCK ? mockSource : httpSource
