import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { it, expect } from 'vitest'

const dir = dirname(fileURLToPath(import.meta.url))
const component = (name: string) => readFileSync(join(dir, '../components/conversation', name), 'utf8')

it('keeps the file tree and preview separately scrollable within the resource list', () => {
  const view = readFileSync(join(dir, 'ArtifactsView.vue'), 'utf8')
  expect(view).toContain('<ResourceList')
  expect(view).toMatch(/artifact-browser min-h-0 flex-1/)
  expect(component('ArtifactList.vue')).toMatch(/overflow-y-auto/)
  expect(component('ArtifactPreview.vue')).toMatch(/overflow-y-auto/)
})

it('uses theme-aware JSON styles for the preview and fallback text', () => {
  const preview = component('ArtifactPreview.vue')
  for (const hex of ['#1e1e1e', '#9cdcfe', '#ce9178', '#b5cea8', '#569cd6', '#d4d4d4', '#7dd3c7']) {
    expect(preview.toLowerCase()).not.toContain(hex)
  }
  expect(preview).toContain('class="json-code-view')
  expect(preview).toContain('fallback-tag')
})
