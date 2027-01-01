import { ref } from 'vue'
import { useRouter } from 'vue-router'
import type { components } from '@/plugins/api/schemas'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'
import { useProjects } from '../contracts/useProjects'

export type Operation = components['schemas']['ProjectLifecycleView']

export function useProjectLifecycle(refreshArchives?: () => Promise<void>) {
  const router = useRouter()
  const { refresh, selection } = useProjects()
  const chats = useConversations()
  const busy = ref(false)
  const target = ref<{ id: string; action: Operation['action']; pending?: Operation }>()

  async function finish(result: Operation) {
    target.value = undefined
    busy.value = true
    try {
      if (result.action === 'delete') void chats.refresh()
      await refresh()
      if (!result.complete) {
        if (refreshArchives) await refreshArchives()
        else await router.replace({ path: '/project', query: { tab: 'archives' } })
        return
      }
      if (result.action === 'restore') selection.value = result.id
      await router.replace({ path: '/project', query: result.action === 'restore' ? { project: result.id } : {} })
    } finally {
      busy.value = false
    }
  }

  return { target, busy, finish }
}
