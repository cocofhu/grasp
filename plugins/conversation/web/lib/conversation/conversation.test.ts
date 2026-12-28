import { describe, expect, it } from 'vitest'
import type { ConversationMessage } from '@/plugins/api/transport/apiTypes'
import { turnsFromMessages } from './acpTurn'
import { repoShort } from '../../contracts/conversationPrefs'
import { conversationErrorText } from '../../contracts/conversationErrors'
import { repoTriggerLabel, sessionRepoLabel, conversationCreateChoices } from '../../contracts/sessionRepos'

const label = () => ''
const chunk = (kind: string, text: string, messageId?: string) => ({ op: 'event', data: { type: 'session_update', update: { sessionUpdate: kind, messageId, content: { type: 'text', text } } } })

describe('acpTurn', () => {
  it('rebuilds turns from persisted messages, replaying events', () => {
    const messages: ConversationMessage[] = [
      { id: 'u1', sessionId: 's', role: 'user', content: 'hi', createdAt: '2026-01-01T00:00:00Z' },
      { id: 'a1', sessionId: 's', role: 'assistant', content: 'Hello', events: [chunk('agent_message_chunk', 'Hello')], status: 'ok', durationMs: 2000, createdAt: '2026-01-01T00:00:03Z' },
      { id: 'u2', sessionId: 's', role: 'user', content: 'again', status: 'stopped', createdAt: '2026-01-01T00:01:00Z' },
      { id: 'a2', sessionId: 's', role: 'assistant', content: 'partial', status: 'stopped', error: '已停止', createdAt: '2026-01-01T00:01:05Z' },
      { id: 'm1', sessionId: 's', role: 'system', content: '会话已关闭', createdAt: '2026-01-01T00:02:00Z' },
    ]
    const turns = turnsFromMessages(messages, label, 'Tool')
    expect(turns.map((x) => x.id)).toEqual(['u:u1', 'a:a1', 'u:u2', 'a:a2', 's:m1'])
    expect(turns[1]!.steps).toEqual([{ kind: 'message', text: 'Hello' }])
    expect(turns[1]!.startedAt).toBe('2026-01-01T00:00:01.000Z')
    expect(turns[2]!.status).toBe('stopped')
    // No events: the persisted text still renders.
    expect(turns[3]!.steps).toEqual([{ kind: 'message', text: 'partial' }])
    expect(turns[3]!.status).toBe('stopped')
    expect(turns[4]!.role).toBe('system')
  })

  it.each<{ events: NonNullable<ConversationMessage['events']>; error?: string }>([
    { events: [{ op: 'event', data: { type: 'error_text', text: 'Unexpected server error. Check server logs for details.' } }, { op: 'event', data: { type: 'prompt_done', stopReason: 'failed' } }], error: 'Unexpected server error. Check server logs for details.' },
    { events: [{ op: 'event', data: { type: 'prompt_done', stopReason: 'failed' } }] },
    { events: [{ op: 'event', data: { type: 'prompt_done', stopReason: 'refusal' } }] },
  ])('recovers provider failures from history incorrectly persisted as ok', ({ events, error }) => {
    const [turn] = turnsFromMessages([{
      id: 'a1', sessionId: 's', role: 'assistant', content: '', status: 'ok', error: '', createdAt: '', events,
    }], label, 'Tool')
    expect(turn).toMatchObject({ status: 'failed', steps: [], streaming: false })
    expect(turn!.error).toBe(error)
  })

  it('keeps the questions and forms an assistant turn raised', () => {
    const questions = [{ id: 'q1', prompt: 'Which?', options: [{ id: 'a', label: 'A' }] }]
    const forms = [{ fields: [{ name: 'url', label: 'URL' }] }]
    const [asked, plain] = turnsFromMessages([
      { id: 'a1', sessionId: 's', role: 'assistant', content: 'Pick', createdAt: '', questions, forms },
      { id: 'a2', sessionId: 's', role: 'assistant', content: 'Done', createdAt: '' },
    ], label, 'Tool')
    expect(asked).toMatchObject({ questions, forms })
    expect(plain!.questions).toBeUndefined()
    expect(plain!.forms).toBeUndefined()
  })

  it('preserves explicit stopped status and stored diagnostics when replaying errors', () => {
    const [turn] = turnsFromMessages([{
      id: 'a1', sessionId: 's', role: 'assistant', content: '', status: 'stopped', error: 'Stopped by user', createdAt: '',
      events: [{ op: 'event', data: { type: 'error_text', text: 'Provider interrupted' } }],
    }], label, 'Tool')
    expect(turn).toMatchObject({ status: 'stopped', error: 'Stopped by user' })
  })

  const tool = { op: 'event', data: { type: 'session_update', update: { sessionUpdate: 'tool_call', toolCallId: 't1', title: 'Shell' } } }

  it('uses the saved timeline regardless of event count', () => {
    const events = [chunk('agent_message_chunk', 'Checking.', 'progress'), tool, chunk('agent_message_chunk', 'Half', 'answer')]
    const full = [...events, ...Array.from({ length: 5997 }, () => chunk('agent_thought_chunk', '.'))]
    const [whole, other] = turnsFromMessages([
      { id: 'a1', sessionId: 's', role: 'assistant', content: 'Checking.\n\nHalf way.', createdAt: '', events },
      { id: 'a2', sessionId: 's', role: 'assistant', content: 'Checking.\n\nHalf way.', createdAt: '', events: full },
    ], label, 'Tool')
    expect(whole!.text).toBe('Checking.\n\nHalf')
    expect(other!.text).toBe('Checking.\n\nHalf')
  })
})

describe('session repos', () => {
  it('labels the trigger and recent sessions from selection order', () => {
    expect(repoTriggerLabel([], () => '', '不绑定仓库')).toBe('不绑定仓库')
    expect(repoTriggerLabel(['a'], (id) => (id === 'a' ? 'grasp' : ''), '不绑定仓库')).toBe('grasp')
    expect(repoTriggerLabel(['a', 'b', 'c'], (id) => id, '不绑定仓库')).toBe('a +2')
    expect(sessionRepoLabel({ repos: [{ position: 0, repositoryId: 'a', name: 'grasp', repoUrl: 'https://github.com/acme/grasp.git', repoDirName: 'grasp' }] })).toBe('grasp')
    expect(sessionRepoLabel({
      repos: [
        { position: 0, repositoryId: 'a', name: 'grasp', repoUrl: 'https://github.com/acme/grasp.git', repoDirName: 'grasp' },
        { position: 1, repositoryId: 'b', name: 'webapp', repoUrl: 'https://github.com/acme/webapp.git', repoDirName: 'webapp' },
      ],
    })).toBe('grasp +1')
    expect(sessionRepoLabel({})).toBe('')
  })



  it('sends branch overrides only when they are non-empty', () => {
    expect(conversationCreateChoices([' a ', 'b'], { a: ' feat ', b: '  ' })).toEqual([
      { repositoryId: 'a', branch: 'feat' },
      { repositoryId: 'b' },
    ])
    expect(conversationCreateChoices([], {})).toEqual([])
  })

  it('interpolates conflict names in the active language', () => {
    const dict: Record<string, string> = {
      'errors.repo_dir_conflict': '目录名 {dir} 被仓库 {repos} 同时使用',
      'errors.branch_invalid_repo': '分支名不能包含空格（{repo}）',
    }
    const t = (key: string, params?: Record<string, unknown>) => {
      let text = dict[key] || key
      for (const [name, value] of Object.entries(params || {})) text = text.replace(`{${name}}`, String(value))
      return text
    }
    const te = (key: string) => key in dict
    expect(conversationErrorText({ code: 'repo_dir_conflict', params: { dir: 'webapp', repos: ['webapp', 'checkout'] } }, t, te, 'zh-CN')).toBe(
      '目录名 webapp 被仓库 webapp、checkout 同时使用',
    )
    expect(conversationErrorText({ code: 'branch_invalid_repo', params: { repo: 'webapp' } }, t, te, 'en')).toBe(
      '分支名不能包含空格（webapp）',
    )
  })
})

it('shortens remote repository URLs for chat', () => {
  expect(repoShort('git@github.com:acme/app.git')).toBe('github.com/acme/app')
  expect(repoShort('https://user@gitlab.com/g/p.git')).toBe('gitlab.com/g/p')
})
