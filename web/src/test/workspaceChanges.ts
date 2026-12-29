import type { ApiSchemas } from '@/plugins/api'

type WorkspaceChangeSnapshot = ApiSchemas['schemas']['WorkspaceChangeSnapshot']

// Keep the browser fixtures in the type-checked test helpers. The comparison
// references identify worktree snapshots, which can change without a commit.
export const savedWorkspaceChanges: WorkspaceChangeSnapshot = {
  id: 'saved', workspace: 'workspace-a', capturedAt: '2026-11-20T08:22:00Z',
  repos: [
    {
      name: 'grasp-deploy', directory: 'grasp-deploy', branch: 'update-deployment', baseBranch: 'main',
      baseSha: 'a1b2c3d4e5f6', headSha: 'b2c3d4e5f6a1',
      from: '7390f3534be29f91edea915bc16b363d057df53d', to: '0a514ea42282525a8ced77c8bd40be12053e9a24',
      added: 5, deleted: 2, fileCount: 3,
      files: [
        {
          id: 'docs', path: 'docs/deploy.md', status: 'M', added: 5, deleted: 1,
          hasBefore: true, hasAfter: true, hasPatch: true,
        },
        {
          id: 'removed', path: 'docs/legacy.md', status: 'D', added: 0, deleted: 1,
          hasBefore: true, hasAfter: false, hasPatch: true,
        },
        {
          id: 'binary', path: 'media/mark.png', status: 'A', added: null, deleted: null,
          hasBefore: false, hasAfter: false, hasPatch: false,
        },
      ],
    },
    {
      name: 'operations', directory: 'operations', branch: 'main', baseBranch: 'main',
      baseSha: 'b2c3d4e5f6a1', headSha: 'b2c3d4e5f6a1',
      from: '084769b2ee956079ed836c7fc44ebc8ef6cb914e', to: '084769b2ee956079ed836c7fc44ebc8ef6cb914e',
      files: [], added: 0, deleted: 0, fileCount: 0,
    },
  ],
}

export const archivedWorkspaceChanges: WorkspaceChangeSnapshot = {
  ...savedWorkspaceChanges,
  repos: [
    savedWorkspaceChanges.repos[0],
    {
      ...savedWorkspaceChanges.repos[1], branch: '', to: 'ee42e132c517e7508e464dfe2a77880fac15ce61',
      fileCount: 1, added: 1,
      files: [{
        id: 'ops', path: 'service.yaml', status: 'M', added: 1, deleted: 0,
        hasPatch: true, hasBefore: true, hasAfter: true,
      }],
    },
  ],
}

export const goWorkspaceChanges: WorkspaceChangeSnapshot = {
  ...savedWorkspaceChanges,
  repos: [{
    ...savedWorkspaceChanges.repos[0], fileCount: 1, added: 3, deleted: 2,
    files: [{
      id: 'go', path: 'server/readiness.go', status: 'M', added: 3, deleted: 2,
      hasPatch: true, hasBefore: true, hasAfter: true,
    }],
  }],
}
