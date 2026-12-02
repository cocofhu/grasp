import { describe, expect, it } from 'vitest'
import type { CredentialItem } from '@/lib/api/api'
import { agentCredentialBody, agentCredentialSummary, agentDraftReady, agentKindSpec, agentPublicFields, agentSecretFieldsSet, isAgentCredential, type AgentCredentialDraft } from './agentCredentials'

const file: CredentialItem = { id: 'c1', type: 'agent', purpose: 'agent', secretKind: 'file', name: 'Kube', configured: true, metadata: { path: '~/.kube/config', content: 'leak?', secretFields: ['content'] } }

function draft(over: Partial<AgentCredentialDraft> = {}): AgentCredentialDraft {
  return { kind: 'file', name: 'Kube', note: '', scope: 'workspace', values: {}, clear: [], ...over }
}

describe('agentCredentials', () => {
  it('reads only non-secret fields and the secret field names', () => {
    expect(isAgentCredential(file)).toBe(true)
    expect(isAgentCredential({ purpose: 'git' })).toBe(false)
    expect(agentPublicFields(file)).toEqual({ path: '~/.kube/config' })
    expect(agentSecretFieldsSet(file)).toEqual(['content'])
    expect(agentSecretFieldsSet({ ...file, metadata: {} })).toEqual([])
    expect(agentKindSpec('cookie')).toBeUndefined()
  })

  it('summarises each kind', () => {
    expect(agentCredentialSummary(file)).toBe('~/.kube/config')
    expect(agentCredentialSummary({ ...file, secretKind: 'api_key', metadata: { envKey: 'K' } })).toBe('K')
    expect(agentCredentialSummary({ ...file, secretKind: 'login', metadata: { url: 'https://x' } })).toBe('https://x')
    expect(agentCredentialSummary({ ...file, secretKind: 'ssh_private_key', metadata: { host: 'h' } })).toBe('h')
    expect(agentCredentialSummary({ ...file, secretKind: 'ssh_private_key', metadata: {} })).toBe('')
    expect(agentCredentialSummary({ ...file, secretKind: 'token' })).toBe('')
  })

  it('counts stored secrets as filled on edit only', () => {
    expect(agentDraftReady(draft({ values: { path: '~/.kube/config' } }))).toBe(false)
    expect(agentDraftReady(draft({ values: { path: '~/.kube/config' } }), file)).toBe(true)
    expect(agentDraftReady(draft({ name: ' ', values: { path: '~/x', content: 'c' } }))).toBe(false)
    expect(agentDraftReady(draft({ values: { path: '~/x', content: 'c' } }))).toBe(true)
  })

  it('builds create and update bodies', () => {
    expect(agentCredentialBody(draft({ name: ' Kube ', values: { path: '~/x', content: 'c' } }))).toEqual({
      purpose: 'agent', secretKind: 'file', name: 'Kube', note: '', fields: { path: '~/x' }, secrets: { content: 'c' }, scope: 'workspace',
    })
    const login = draft({ kind: 'login', values: { url: 'u', username: 'n', password: '', totpSecret: 'x' }, clear: ['totpSecret'] })
    expect(agentCredentialBody(login, file)).toEqual({
      purpose: 'agent', secretKind: 'login', name: 'Kube', note: '', fields: { url: 'u', username: 'n' }, secrets: {}, clearSecrets: ['totpSecret'],
    })
  })
})
