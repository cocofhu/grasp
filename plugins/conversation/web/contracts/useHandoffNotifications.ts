import { onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { useToast } from '@/plugins/api/composables/useToast'
import { isConversationActive, useConversations } from './useConversations'

/** Compare the owner's session list, so socket retries and sidebar polls
 * announce each new conversation once and skip existing history at sign-in. */
export function useHandoffNotifications() {
  const { t } = useI18n()
  const router = useRouter()
  const { user } = useAuth()
  const toast = useToast()
  const { sessions, loaded } = useConversations()
  const notices = new Map<string, number>()
  const seen = new Set<string>()
  let initialized = false
  let watermark = 0
  function clear() {
    initialized = false
    watermark = 0
    seen.clear()
    notices.forEach((id) => toast.dismiss(id))
    notices.clear()
  }
  onBeforeUnmount(clear)
  watch(() => user.value?.username, clear, { flush: 'sync' })
  watch(
    [loaded, () => sessions.value.filter((row) => row.sourceSessionId)],
    ([ready, rows]) => {
      if (!ready || !user.value) return
      const previous = watermark
      for (const row of rows) {
        if (row.userId !== user.value.username || seen.has(row.id)) continue
        seen.add(row.id)
        const created = Date.parse(row.createdAt)
        if (created > watermark) watermark = created
        if (!initialized || !isConversationActive(row) || created < previous || router.currentRoute.value.params.id === row.id) continue
        const notice = toast.show(t('projects.started', { agent: row.agentName }), 'success', {
          action: { label: t('projects.openTarget'), run: () => void router.push('/conversations/' + row.id) },
        })
        notices.set(row.id, notice)
      }
      initialized = true
      for (const [target, id] of notices) {
        if (!rows.some((row) => row.id === target)) toast.dismiss(id)
        if (!toast.toasts.value.some((item) => item.id === id)) notices.delete(target)
      }
    },
    { immediate: true },
  )
}
