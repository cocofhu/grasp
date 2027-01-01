import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useProjects } from '@plugins/projects/web/contracts/useProjects'
import { codedErrorMessage } from '@/plugins/api/transport/apiErrors'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { api } from '../../contracts/client'
import { useConversations } from '../../contracts/useConversations'

type Match = Awaited<ReturnType<typeof api.searchConversationMessages>>['matches'][number]
export interface SearchResult {
  session: Conversation
  title: string
  detail: string
  matches: Match[]
}

export function useConversationSearch() {
  const { t } = useI18n()
  const projects = useProjects()
  const chats = useConversations()
  const projectId = computed(() => projects.home.value?.id)
  const text = ref('')
  const query = computed(() => text.value.trim())
  const matches = shallowRef<Match[]>([])
  const cursor = ref<string>()
  const searching = ref(false)
  const messageError = ref('')
  const unavailable = computed(() => (!projectId.value && projects.error.value) || (!chats.loaded.value && chats.error.value))
  const initial = computed(() => !unavailable.value && ((!projectId.value && projects.loading.value) || !chats.loaded.value))
  function refresh() {
    void projects.refresh()
    void chats.refresh()
  }
  if (!projectId.value || !chats.loaded.value) refresh()

  let controller: AbortController
  async function loadMessages() {
    const { signal } = controller
    const project = projectId.value
    if (!project || !query.value) return
    searching.value = true
    messageError.value = ''
    try {
      const page = await api.searchConversationMessages({ projectId: project, query: query.value, cursor: cursor.value }, signal)
      if (signal.aborted) return
      matches.value = [...matches.value, ...page.matches]
      cursor.value = page.nextCursor
    } catch (err) {
      if (!signal.aborted) messageError.value = codedErrorMessage(err) || t('shell.chatSearch.messageFailure')
    } finally {
      if (!signal.aborted) searching.value = false
    }
  }
  watch([projectId, query], ([project, term], _, onCleanup) => {
    matches.value = []
    cursor.value = undefined
    messageError.value = ''
    searching.value = !!(project && term)
    controller = new AbortController()
    const timer = searching.value ? window.setTimeout(loadMessages, 220) : undefined
    onCleanup(() => {
      window.clearTimeout(timer)
      controller.abort()
    })
  }, { immediate: true })

  const terms = computed(() => query.value.toLowerCase().split(/\s+/).filter(Boolean))
  const pattern = computed(() => {
    if (!terms.value.length) return null
    const literal = terms.value.map(word => word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
    return new RegExp('(' + literal.join('|') + ')', 'giu')
  })
  const groups = computed(() => {
    const tasks = new Map(projects.home.value?.spaces.filter(s => s.kind === 'default').map(s => [s.taskId, s.name]))
    const byChat = new Map<string, Match[]>()
    for (const hit of matches.value) {
      const list = byChat.get(hit.sessionId) ?? []
      list.push(hit)
      byChat.set(hit.sessionId, list)
    }
    const titles: SearchResult[] = []
    const messages: SearchResult[] = []
    const sessions = chats.sessions.value.filter(s => projectId.value && s.projectId === projectId.value)
      .sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt))
    for (const session of sessions) {
      const title = session.title || t('pages.conversation.untitled')
      const detail = tasks.get(session.taskId ?? '') || session.agentName
      const hits = byChat.get(session.id) ?? []
      const fields = [title, detail, session.taskId, session.id, session.spaceId].join(' ').toLowerCase()
      if (terms.value.every(term => fields.includes(term))) {
        titles.push({ session, title, detail, matches: hits })
      } else if (hits.length) {
        messages.push({ session, title, detail: hits[0].snippet, matches: hits })
      }
    }
    if (!query.value) return [{ label: t('shell.chatSearch.recent'), messages: false, items: titles.slice(0, 12) }]
    return [
      { label: t('shell.chatSearch.titles'), messages: false, items: titles },
      { label: t('shell.chatSearch.messages'), messages: true, items: messages },
    ].filter(group => group.items.length)
  })
  const rows = computed(() => groups.value.flatMap(group => group.items))
  const loading = computed(() => initial.value || (searching.value && !cursor.value))
  return { text, query, pattern, groups, rows, projectId, loading, unavailable, refresh, messageError, searching, cursor, loadMessages }
}
