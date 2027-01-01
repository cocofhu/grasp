// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { sideParent, workspaceChats } from '../../contracts/sideChatTree'
import { beginSubmission, finishSubmission, discardDrafts } from '../../contracts/sessionDrafts'
import type { Subagent } from './subagents'
import { draftTab, subagentsTab, useSideChats } from './useSideChats'

const main = {
  id: 'main', projectId: 'project', taskId: 'task', spaceId: 'default', status: 'running',
  createdAt: '2026-01-01T00:00:00Z',
} as Conversation
const review = { ...main, id: 'review', sourceSessionId: main.id }
const sibling = { ...main, id: 'legacy', createdAt: '2026-01-02T00:00:00Z' }
const copy: Conversation = { ...review, id: 'copy', workspaceKind: 'isolated', spaceId: 'other' }

describe('shared chats', () => {
  it.each([false, true])('replaces a submitted draft tab without stealing focus (switched=%s)', async switched => {
    const scope = effectScope()
    const rows = ref([main, sibling])
    const key = 'side:' + main.id
    try {
      const chats = scope.run(() => useSideChats(ref(main), { sessions: rows, loaded: ref(true) }, () => '', vi.fn()))!
      chats.open()
      const request = beginSubmission(key, { text: 'Review', images: [], tokens: [], picks: [] })
      if (switched) chats.open(sibling.id)
      rows.value.push(review)
      await finishSubmission(key, request, review)
      expect(chats.active.value).toBe(switched ? sibling.id : review.id)
      expect(chats.tabs.value).toContain(review.id)
      expect(chats.tabs.value).not.toContain(draftTab)
      expect(chats.pending.value).toBe(false)
    } finally {
      scope.stop()
      discardDrafts()
      sessionStorage.removeItem('grasp.sideTabs:' + main.id)
    }
  })

  it('keeps a private chat apart from a shared thread on the same checkout', () => {
    const shared = { ...sibling, shared: true }
    const child = { ...review, sourceSessionId: shared.id, shared: true }
    const rows = [main, child, shared]
    expect(workspaceChats(rows)).toEqual([{ main, sides: [] }, { main: shared, sides: [child] }])
    expect(sideParent(child, rows)).toBe(shared)
    expect(sideParent(shared, rows)).toBeUndefined()
  })

  it('groups each checkout independently of task, lifecycle and list order', () => {
    const handoff = { ...copy, id: 'child', sourceSessionId: copy.id }
    const rows = [handoff, sibling, review, { ...main, status: 'closed' as const }, copy]
    expect(sideParent(handoff, rows)?.id).toBe(copy.id)
    expect(sideParent(copy, rows)).toBeUndefined()
    expect(sideParent(review, rows)?.id).toBe(main.id)
    expect(sideParent(sibling, rows.reverse())?.id).toBe(main.id)
    expect(workspaceChats(rows)).toHaveLength(2)
  })

  it('never groups unrelated projects, retained history or unassigned sessions', () => {
    const rows = [main, { ...review, projectId: 'other' }, { ...sibling, workspaceDeleted: true },
      { ...main, id: 'x', spaceId: undefined }, { ...main, id: 'y', spaceId: undefined }]
    expect(workspaceChats(rows).every(group => group.sides.length === 0)).toBe(true)
  })

  it('keeps saved tabs until the full list arrives, even if the parent and a draft open first', async () => {
    const scope = effectScope()
    const key = 'grasp.sideTabs:' + main.id
    const saved = JSON.stringify([sibling.id, review.id, copy.id, 'deleted'])
    sessionStorage.setItem(key, saved)
    const parent = ref<Conversation | null>(null)
    const sessions = ref<Conversation[]>([])
    const loaded = ref(false)
    try {
      const chats = scope.run(() => useSideChats(parent, { sessions, loaded }, () => '', vi.fn()))!
      parent.value = main
      await nextTick()
      expect(chats.tabs.value).toEqual([])
      expect(sessionStorage.getItem(key)).toBe(saved)
      sessions.value = [main]
      chats.open()
      await nextTick()
      expect(chats.tabs.value).toEqual([draftTab])
      expect(sessionStorage.getItem(key)).toBe(saved)
      sessions.value = [main, review, sibling, copy]
      loaded.value = true
      await nextTick()
      expect(chats.tabs.value).toEqual([sibling.id, review.id, draftTab])
      expect(chats.active.value).toBe(draftTab)
      expect(JSON.parse(sessionStorage.getItem(key)!)).toEqual([sibling.id, review.id])
    } finally {
      scope.stop()
      sessionStorage.removeItem(key)
    }
  })

  it('uses the current parent when the list and a different chat load in the same tick', async () => {
    const scope = effectScope()
    const other = { ...copy, id: 'other-main', sourceSessionId: undefined }
    const child = { ...copy, id: 'other-side', sourceSessionId: other.id }
    const parent = ref<Conversation>(main)
    const store = { sessions: ref<Conversation[]>([]), loaded: ref(false) }
    const firstKey = 'grasp.sideTabs:' + main.id
    const otherKey = 'grasp.sideTabs:' + other.id
    sessionStorage.setItem(firstKey, JSON.stringify([review.id]))
    sessionStorage.setItem(otherKey, JSON.stringify([child.id, review.id, 'deleted']))
    try {
      const chats = scope.run(() => useSideChats(parent, store, () => '', vi.fn()))!
      store.sessions.value = [main, review, other, child]
      store.loaded.value = true
      parent.value = other
      await nextTick()
      expect(chats.tabs.value).toEqual([child.id])
      expect(JSON.parse(sessionStorage.getItem(firstKey)!)).toEqual([review.id])
      expect(JSON.parse(sessionStorage.getItem(otherKey)!)).toEqual([child.id])
      store.sessions.value = [main, review, other]
      await nextTick()
      expect(chats.tabs.value).toEqual([])
      expect(sessionStorage.getItem(otherKey)).toBeNull()
    } finally {
      scope.stop()
      sessionStorage.removeItem(firstKey)
      sessionStorage.removeItem(otherKey)
    }
  })

  it('restores only authorized sibling IDs, deduplicates names and keeps closed tabs closed', async () => {
    const scope = effectScope()
    const key = 'grasp.sideTabs:' + main.id
    sessionStorage.setItem(key, JSON.stringify([copy.id, review.id, review.id, draftTab, sibling.id]))
    const sessions = ref([main, { ...review, title: 'Check' }, { ...sibling, title: 'Check' }, copy])
    try {
      const chats = scope.run(() => useSideChats(ref(main), { sessions, loaded: ref(true) }, () => sibling.id, vi.fn()))!
      expect(chats.tabs.value).toEqual([review.id, sibling.id])
      expect(chats.active.value).toBe(sibling.id)
      expect(chats.titles.value.get(sibling.id)).not.toBe(chats.titles.value.get(review.id))
      chats.close(review.id)
      chats.open()
      await nextTick()
      expect(JSON.parse(sessionStorage.getItem(key)!)).toEqual([sibling.id])
    } finally {
      scope.stop()
      sessionStorage.removeItem(key)
    }
  })

  it('ignores foreign IDs, switches tabs on removal and marks background replies', async () => {
    const scope = effectScope()
    const rows = ref([main, review, { ...sibling, busy: true }, copy])
    const requested = ref(copy.id)
    const select = vi.fn((id: string) => { requested.value = id })
    const chats = scope.run(() => useSideChats(ref(main), { sessions: rows, loaded: ref(true) }, () => requested.value, select))!
    try {
      expect(chats.active.value).toBe('')
      chats.open(review.id)
      await nextTick()
      rows.value[2]!.busy = false
      await nextTick()
      expect(chats.unread.value.has(sibling.id)).toBe(true)
      chats.open(sibling.id)
      await nextTick()
      expect(chats.unread.value.size).toBe(0)
      rows.value.splice(2, 1)
      await nextTick()
      expect(chats.active.value).toBe(review.id)
      chats.open()
      expect(chats.active.value).toBe(draftTab)
      chats.home()
      expect(chats.active.value).toBe('')
      expect(chats.tabs.value).toEqual([review.id, draftTab])
    } finally {
      scope.stop()
    }
  })
})

it('keeps observed transcripts out of the route, persisted session IDs and workspace chat list', async () => {
  const scope = effectScope()
  const storage = 'grasp.sideTabs:' + main.id
  const parent = ref<Conversation>(main)
  const store = { sessions: ref([main, review]), loaded: ref(true) }
  const agents = ref<Subagent[]>([review.id, 'two'].map(key => ({
    key, id: key, name: 'Review', summary: '', status: 'running', turns: [],
  })))
  const requested = ref(review.id)
  const select = vi.fn((id: string) => { requested.value = id })
  const chats = scope.run(() => useSideChats(parent, store, () => requested.value, select, agents))!
  try {
    chats.open(subagentsTab)
    await nextTick()
    expect(chats.active.value).toBe(subagentsTab)
    chats.openAgent('missing')
    expect(chats.active.value).toBe(subagentsTab)
    chats.openAgent(review.id)
    const first = chats.active.value
    expect(first).not.toBe(review.id)
    expect(chats.selectedAgent.value?.key).toBe(review.id)
    chats.openAgent('two')
    expect(chats.active.value).not.toBe(first)
    expect(chats.tabs.value).toEqual([review.id, subagentsTab, chats.active.value])
    await nextTick()
    expect(JSON.parse(sessionStorage.getItem(storage)!)).toEqual([review.id])
    expect(select.mock.calls.every(([id]) => !id)).toBe(true)
    expect(chats.rows.value).toEqual([review])
    agents.value = []
    await nextTick()
    expect(chats.active.value).toBe(review.id)
    expect(chats.tabs.value).toEqual([review.id])
    expect(chats.selectedAgent.value).toBeUndefined()
  } finally {
    scope.stop()
    sessionStorage.removeItem(storage)
  }
})
