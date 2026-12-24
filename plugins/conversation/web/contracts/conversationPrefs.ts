import { ACP_BACKENDS } from '@/plugins/api/shared/regionPolicy'


export function backendLabel(id: string | undefined): string {
  return ACP_BACKENDS.find((b) => b.id === id)?.label ?? String(id || '')
}

const AGENT_KEY = 'grasp.home.lastConversationAgent'

function read(key: string): string {
  try {
    return localStorage.getItem(key) ?? ''
  } catch {
    return ''
  }
}

function write(key: string, value: string) {
  try {
    if (value) localStorage.setItem(key, value)
    else localStorage.removeItem(key)
  } catch {
    /* private mode */
  }
}

export const conversationPrefs = {
  lastAgent: () => read(AGENT_KEY),
  setLastAgent: (name: string) => write(AGENT_KEY, name),
}

/** "github.com/acme/app" style short form of a repo URL. */
export function repoShort(url: string): string {
  const s = String(url || '').trim()
  if (!s) return ''
  const scp = /^[\w.-]+@([^:]+):(.+)$/.exec(s)
  const body = scp ? `${scp[1]}/${scp[2]}` : s.replace(/^[a-z+]+:\/\//i, '').replace(/^[^@/]+@/, '')
  return body.replace(/\.git$/i, '').replace(/\/+$/, '')
}
