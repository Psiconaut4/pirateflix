import { reactive } from 'vue'

export interface Toast {
  id: number
  text: string
}

export const toasts = reactive<{ list: Toast[] }>({ list: [] })

let counter = 0

export function showToast(text: string, ms: number = 3500): void {
  counter++
  const id = counter
  toasts.list.push({ id, text })
  setTimeout(() => {
    toasts.list = toasts.list.filter((t) => t.id !== id)
  }, ms)
}
