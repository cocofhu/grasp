// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import RunDiagnosticsButton from './RunDiagnosticsButton.vue'
import { api } from '@/lib/api/api'
import pages from '@/locales/en/pages.json'
import common from '@/locales/en/common.json'

vi.mock('@/lib/api/api', () => ({ api: { previewRunDiagnostics: vi.fn(), exportRunDiagnostics: vi.fn() } }))
vi.mock('@/lib/agent/agentIO', () => ({ downloadZip: vi.fn() }))

describe('workflow diagnostic download', () => {
  it('previews the run and downloads only the content the user selected', async () => {
    vi.mocked(api.previewRunDiagnostics).mockResolvedValue({ mode: 'live', busy: true, instances: 2, gaps: true, sources: [] })
    vi.mocked(api.exportRunDiagnostics).mockResolvedValue({ blob: new Blob(), filename: 'run.zip' })
    const wrapper = mount(RunDiagnosticsButton, {
      attachTo: document.body,
      props: { runId: 'run-review' },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { ...pages, ...common } } })] },
    })
    try {
      for (const content of [false, true]) {
        await wrapper.get('[data-testid="run-diagnostics-button"]').trigger('click')
        await flushPromises()
        expect(api.previewRunDiagnostics).toHaveBeenCalledWith('run-review', expect.any(AbortSignal))
        const checkbox = document.querySelector<HTMLInputElement>('[data-testid="run-trace-export-include-content"]')!
        expect(checkbox.checked).toBe(false)
        expect(document.querySelector('[data-testid="run-trace-export-gaps"]')).not.toBeNull()
        if (content) checkbox.click()
        document.querySelector<HTMLButtonElement>('[data-testid="run-trace-export-download"]')!.click()
        await flushPromises()
        expect(api.exportRunDiagnostics).toHaveBeenLastCalledWith('run-review', { content, signal: expect.any(AbortSignal) })
      }
    } finally {
      wrapper.unmount()
    }
  })
})
