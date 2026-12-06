import { describe, expect, it } from 'vitest'
import type { Agent } from '../api/apiTypes'
import type { WFNode } from '../shared/types'
import { agentLanguage, languageOverriddenAgents } from './agentLanguage'

const agent = (name: string, language?: Agent['language']) => ({ name, acpBackend: 'cursor', language }) as Agent
const node = (id: string, profile: string): WFNode => ({ id, type: 'agent', label: id, x: 0, y: 0, config: { agent_profile: profile } }) as WFNode

describe('agentLanguage', () => {
  it('treats an unset Agent language as Chinese', () => {
    expect(agentLanguage(agent('a'))).toBe('zh-CN')
    expect(agentLanguage(agent('a', ''))).toBe('zh-CN')
    expect(agentLanguage(agent('a', 'en'))).toBe('en')
  })

  it('lists each Agent whose language the workflow overrides once', () => {
    const agents = [agent('Clarify'), agent('Implement', 'en'), agent('Review', 'zh-CN')]
    const nodes = [node('n1', 'Clarify'), node('n2', 'Implement'), node('n3', 'Clarify'), node('n4', 'Missing'),
      { id: 'in', type: 'input', label: 'in', x: 0, y: 0, config: {} } as WFNode]
    expect(languageOverriddenAgents({ nodes, language: 'en' }, agents)).toEqual(['Clarify'])
    expect(languageOverriddenAgents({ nodes, language: 'zh-CN' }, agents)).toEqual(['Implement'])
    expect(languageOverriddenAgents({ nodes, language: '' }, agents)).toEqual([])
    expect(languageOverriddenAgents({ nodes }, agents)).toEqual([])
  })
})
