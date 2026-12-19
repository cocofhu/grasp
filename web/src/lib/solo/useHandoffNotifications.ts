import { onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAuth } from '@/lib/composables/useAuth'
import { useToast } from '@/lib/composables/useToast'
import { useSoloSessions } from './useSoloSessions'

/** Compare the owner's session list, so socket retries and sidebar polls
 * announce each new conversation once and skip existing history at sign-in. */
export function useHandoffNotifications() {
  const { t } = useI18n()
  const router = useRouter()
  const { user } = useAuth()
  const toast = useToast()
  const { sessions, loaded } = useSoloSessions()
  const notices = new Map<string, number>()
  function clear() {
    notices.forEach((id) => toast.dismiss(id))
    notices.clear()
  }
  onBeforeUnmount(clear)
  watch(() => user.value?.username, clear, { flush: 'sync' })
  watch(
    [loaded, () => sessions.value.filter((row) => row.sourceSessionId)],
    ([ready, rows], [wasReady, previous]) => {
      if (!ready || !wasReady || !user.value) return
      const known = new Set(previous.map((row) => row.id))
      for (const row of rows) {
        if (known.has(row.id) || row.userId !== user.value.username || router.currentRoute.value.params.id === row.id) continue
        const notice = toast.show(t('projects.started', { agent: row.agentName }), 'success', {
          action: { label: t('projects.openTarget'), run: () => void router.push('/solo/' + row.id) },
        })
        notices.set(row.id, notice)
      }
      for (const [target, id] of notices) {
        if (!rows.some((row) => row.id === target)) toast.dismiss(id)
        if (!toast.toasts.value.some((item) => item.id === id)) notices.delete(target)
      }
    },
  )
}
