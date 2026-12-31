import { expect, it, vi } from 'vitest'
import type { ArtifactFeature } from './api/artifact'
import { createFeatureRegistry } from './api/registry'

it('orders lazy registrations by priority and ID independently of plugin assembly order', () => {
  const registry = createFeatureRegistry()
  const load = vi.fn()
  const registration = { extensions: ['.draw'], load }
  registry.add('example', {
    requires: ['artifact.preview'],
    register(r) {
      r.registerArtifactPreview({ ...registration, id: 'example.b' })
      r.registerArtifactPreview({ ...registration, id: 'example.c', priority: 1 })
      r.registerArtifactPreview({ ...registration, id: 'example.a' })
    },
  })
  expect(() => registry.features()).toThrow('needs artifact.preview')
  registry.add('artifact', {
    provides: ['artifact.preview'],
    register(r) { r.registerArtifacts({} as ArtifactFeature) },
  })
  expect(registry.features().artifactPreviews.map(p => p.id)).toEqual(['example.c', 'example.a', 'example.b'])
  expect(load).not.toHaveBeenCalled()
  expect(createFeatureRegistry().features().artifactPreviews).toEqual([])
  registry.add('other', {
    requires: ['artifact.preview'],
    register(r) { r.registerArtifactPreview({ ...registration, id: 'example.a' }) },
  })
  expect(() => registry.features()).toThrow('Duplicate artifact preview')
})
