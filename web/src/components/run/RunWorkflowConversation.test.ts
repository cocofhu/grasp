// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { expect, it, vi } from 'vitest'
import type { Run } from '@/lib/shared/types'
import messages from '@/locales/en/pages.json'
import RunWorkflowConversation from './RunWorkflowConversation.vue'

vi.mock('@/lib/solo/useSoloSessions', () => ({
  useSoloSessions: () => ({ sessions: { value: [] }, remove: vi.fn() }),
}))
vi.mock('@/components/solo/SoloSessionPane.vue', () => ({
  default: { props: ['presentation'], template: '<div data-testid="session" :data-revision="presentation.revision" />' },
}))

it.each([
  ['cancelled', messages.pages.clarify.followEndedCancelled],
  ['failed', messages.pages.clarify.followEndedFailed],
  ['completed', messages.pages.clarify.followEnded],
] as const)('shows the %s outcome when a run ends before opening a session', async (status, outcome) => {
  const queued = { id: 'run-1', status: 'queued', workflowSession: { canWrite: true } } as Run
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: messages } })
  const wrapper = mount(RunWorkflowConversation, {
    props: { run: queued },
    global: { plugins: [i18n], stubs: { Icon: true } },
  })
  try {
    expect(wrapper.text()).toBe(messages.pages.runLive.loading)
    await wrapper.setProps({ run: { ...queued, status } })
    expect(wrapper.text()).toBe(outcome)

    // Existing sessions must still show their history after the run ends.
    await wrapper.setProps({ run: { ...queued, status, workflowSession: { id: 's', canWrite: true } } })
    expect(wrapper.find('[data-testid="session"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain(outcome)
  } finally {
    wrapper.unmount()
  }
})

it('keeps history but disables sending until the retried visit is ready', async () => {
  const run = { id: 'r', status: 'failed', workflowSession: {
    id: 's', canWrite: true, transcript: { agentReady: true, visitId: 1 },
  } } as Run
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: messages } })
  const wrapper = mount(RunWorkflowConversation, {
    props: { run }, global: { plugins: [i18n], stubs: { Icon: true } },
  })
  const revision = () => wrapper.get('[data-testid="session"]').attributes('data-revision')
  try {
    expect(revision()).toBeUndefined()
    for (const agentReady of [false, true]) {
      await wrapper.setProps({ run: { ...run, status: 'running', workflowSession: {
        ...run.workflowSession, transcript: { ...run.workflowSession?.transcript, visitId: 2, agentReady },
      } } as Run })
      expect(revision()).toBe(agentReady ? '2' : undefined)
    }
  } finally {
    wrapper.unmount()
  }
})
