import { effectScope, ref, watch } from 'vue'
import { api } from '@plugins/identity/web/contracts/client'
import type { Installation } from '@/plugins/api/shared/types'
import { useAuth } from '@/plugins/api/composables/useAuth'

const installation = ref<Installation | null>(null)
const loading = ref(false)
const error = ref('')
let generation = 0
let controller: AbortController | null = null
let pending: Promise<Installation | null> | null = null
let watching = false

function reset() {
  generation++
  controller?.abort()
  controller = null
  pending = null
  installation.value = null
  loading.value = false
  error.value = ''
}

function ensureLoaded(): Promise<Installation | null> {
  const { ready, user } = useAuth()
  if (!ready.value || !user.value) return Promise.resolve(null)
  if (installation.value) return Promise.resolve(installation.value)
  if (pending) return pending
  const current = ++generation
  controller = new AbortController()
  loading.value = true
  error.value = ''
  pending = api.getInstallation({ signal: controller.signal }).then((result) => {
    if (current !== generation) return null
    if (typeof result?.name !== 'string') throw new Error('The installation could not be loaded')
    installation.value = result
    return result
  }).catch((cause: unknown) => {
    if (current === generation) error.value = cause instanceof Error ? cause.message : String(cause)
    return null
  }).finally(() => {
    if (current === generation) {
      loading.value = false
      controller = null
      pending = null
    }
  })
  return pending
}

/** Authenticated singleton metadata. Public pages do not need to call this composable. */
export function useInstallationContext() {
  const { ready, user } = useAuth()
  if (!watching) {
    watching = true
    // Detached from component lifetimes: one shared context follows the signed-in identity.
    effectScope(true).run(() => watch(() => ready.value ? user.value?.username || '' : undefined, () => {
      reset()
      if (ready.value && user.value) void ensureLoaded()
    }, { immediate: true, flush: 'sync' }))
  }
  return {
    installation,
    loading,
    error,
    ensureLoaded,
    reload: () => { reset(); return ensureLoaded() },
    reset,
  }
}
