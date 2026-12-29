import { expect, it } from 'vitest'
import { archivedWorkspaceChanges, goWorkspaceChanges, savedWorkspaceChanges } from '@/test/workspaceChanges'
import type { WorkspaceChangeSnapshot } from './workspaceChangesClient'

const snapshots: WorkspaceChangeSnapshot[] = [savedWorkspaceChanges, archivedWorkspaceChanges, goWorkspaceChanges]

it('keeps browser snapshots consistent with their comparison ranges and file totals', () => {
  for (const snapshot of snapshots) {
    for (const repo of snapshot.repos) {
      expect(repo.from).toMatch(/^[0-9a-f]{40}$/)
      expect(repo.to).toMatch(/^[0-9a-f]{40}$/)
      expect(repo.fileCount).toBe(repo.files.length)
      expect(repo.added).toBe(repo.files.reduce((sum, file) => sum + (file.added ?? 0), 0))
      expect(repo.deleted).toBe(repo.files.reduce((sum, file) => sum + (file.deleted ?? 0), 0))
    }
  }
})
