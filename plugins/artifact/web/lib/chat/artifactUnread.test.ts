import { describe, expect, it } from 'vitest'
import type { Artifact } from '@/plugins/api/shared/types'
import { artifactButtonAriaLabel, changedArtifacts } from './artifactUnread'

const labels = {
  open: '打开产物',
  close: '关闭产物',
  unread: (count: string) => `打开产物，${count} 项未查看`,
  cap: '打开产物，99 项及以上未查看',
}

describe('session artifact unread count', () => {
  const a: Artifact = { id: 'a', name: 'a.md', sessionId: 's', kind: 'markdown', revision: 1, sizeBytes: 3, createdAt: 't' }
  const b: Artifact = { ...a, id: 'b', name: 'b.md' }
  it('ignores the initial history, a reset, reordered files, and deletions', () => {
    expect(changedArtifacts(undefined, [a])).toBe(0)
    expect(changedArtifacts([a], undefined)).toBe(0)
    expect(changedArtifacts([a, b], [b, a])).toBe(0)
    expect(changedArtifacts([a, b], [b])).toBe(0)
  })
  it('counts new files and same-name updates in one refresh', () => {
    expect(changedArtifacts([], [a])).toBe(1)
    expect(changedArtifacts([a], [b, { ...a, revision: 2 }])).toBe(2)
  })
})

describe('artifact button accessible name', () => {
  it('includes the unseen count only while the panel is closed and the count is positive', () => {
    expect(artifactButtonAriaLabel(false, 0, labels)).toBe('打开产物')
    expect(artifactButtonAriaLabel(true, 2, labels)).toBe('关闭产物')
    expect(artifactButtonAriaLabel(false, 2, labels)).toBe('打开产物，2 项未查看')
    expect(artifactButtonAriaLabel(false, 99, labels)).toBe('打开产物，99 项及以上未查看')
    expect(artifactButtonAriaLabel(false, 120, labels)).toBe('打开产物，99 项及以上未查看')
  })
})
