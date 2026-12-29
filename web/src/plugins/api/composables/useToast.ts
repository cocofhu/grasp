import { ref } from 'vue'

type ToastType = 'default' | 'success' | 'error' | 'warn'

interface ToastItem {
  id: number
  message: string
  type: ToastType
  action?: ToastAction
}

interface ToastAction {
  label: string
  run: () => void
}

let idCounter = 0
const toasts = ref<ToastItem[]>([])

export function useToast() {
  function dismiss(id: number) {
    toasts.value = toasts.value.filter((t) => t.id !== id)
  }

  function show(message: string, type: ToastType = 'default', opts?: { action?: ToastAction }): number {
    const id = ++idCounter
    toasts.value.push({ id, message, type, action: opts?.action })
    setTimeout(() => dismiss(id), opts?.action ? 5000 : 2600)
    return id
  }

  function runAction(id: number) {
    const item = toasts.value.find((t) => t.id === id)
    dismiss(id)
    item?.action?.run()
  }

  return {
    toasts,
    show,
    dismiss,
    runAction,
    success: (message: string) => show(message, 'success'),
    error: (message: string) => show(message, 'error'),
    warn: (message: string) => show(message, 'warn'),
  }
}
