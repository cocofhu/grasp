import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@plugins/sandbox/web/contracts/client'
import type { SandboxLogView } from '@/plugins/api/transport/apiTypes'
import { codedErrorMessage } from '@/plugins/api/transport/apiErrors'
import { isAbortError } from '@/plugins/api/shared/loadingRequest'

/** Refreshes can fail while the last successful log for the same sandbox remains readable. */
export function useSandboxLog(sandboxId: () => number) {
  const { t } = useI18n()
  const log = ref<SandboxLogView | null>(null)
  const logLoading = ref(false)
  const logError = ref('')
  let displayedId: number | undefined
  let request: AbortController | undefined

  async function fetchLog() {
    request?.abort()
    const id = sandboxId()
    if (displayedId !== id) log.value = null
    logError.value = ''
    if (!Number.isSafeInteger(id) || id <= 0) {
      logLoading.value = false
      return
    }

    request = new AbortController()
    const { signal } = request
    logLoading.value = true
    try {
      const next = await api.sandboxLog(id, { signal })
      if (signal.aborted || id !== sandboxId()) return
      displayedId = id
      log.value = next
    } catch (error) {
      if (signal.aborted || id !== sandboxId() || isAbortError(error)) return
      logError.value = codedErrorMessage(error) || t('pages.sandboxConsole.logFailed')
    } finally {
      if (!signal.aborted) logLoading.value = false
    }
  }

  onBeforeUnmount(() => request?.abort())
  return { log, logLoading, logError, fetchLog }
}
