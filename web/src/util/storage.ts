// localStorage com tratamento de falhas (TVs/janelas privadas podem bloquear).

const memory: Record<string, string> = {}

export function getItem(key: string): string | null {
  try {
    const v = window.localStorage.getItem(key)
    if (v !== null) return v
  } catch {
    // cai para a memória
  }
  return Object.prototype.hasOwnProperty.call(memory, key) ? memory[key] : null
}

export function setItem(key: string, value: string): void {
  memory[key] = value
  try {
    window.localStorage.setItem(key, value)
  } catch {
    // fica só na memória
  }
}

export function removeItem(key: string): void {
  delete memory[key]
  try {
    window.localStorage.removeItem(key)
  } catch {
    // ignora
  }
}

export function readJSON<T>(key: string, fallback: T): T {
  const raw = getItem(key)
  if (raw === null) return fallback
  try {
    return JSON.parse(raw) as T
  } catch {
    return fallback
  }
}

export function writeJSON(key: string, value: unknown): void {
  setItem(key, JSON.stringify(value))
}
