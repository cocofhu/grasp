// @vitest-environment happy-dom
import { reactive } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import { hydrateStudioDraft, type DraftFile } from '../../lib/agent/agentStudioDraft'
import AgentSkillsPanel from './AgentSkillsPanel.vue'

const mocks = vi.hoisted(() => ({ copy: vi.fn(), success: vi.fn(), error: vi.fn() }))
vi.mock('@/plugins/api/shared/copyToClipboard', () => ({ copyToClipboard: mocks.copy }))
vi.mock('@/plugins/api/composables/useToast', () => ({ useToast: () => mocks }))
vi.mock('./MarkdownSplitEditor.vue', () => ({ default: { props: ['modelValue'], methods: { startEditing() {} }, template: '<div>{{ modelValue }}</div>' } }))
vi.mock('@/components/ui/CodeEditor.vue', () => ({ default: {
  props: ['modelValue', 'language'], emits: ['update:modelValue'],
  template: `<textarea :data-lang="language" :value="modelValue" @input="$emit('update:modelValue', $event.target.value)" />`,
} }))

const role = { path: 'AGENTS.md', content: '# Role' }
const reviewSkill = { path: 'skills/review/SKILL.md', content: '---\nname: Review PR\ndescription: Review a change\n---\n# Instructions' }
const byId = (id: string) => '[data-testid="' + id + '"]'

function mountPanel(files: DraftFile[]) {
  const draft = reactive(hydrateStudioDraft({ name: 'alpha', acpBackend: 'cursor', files }))
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages } } })
  const wrapper = mount(AgentSkillsPanel, {
    props: { draft, isMobile: false },
    global: { plugins: [i18n], directives: { hoverInk: {} }, stubs: { teleport: true, transition: true } },
  })
  return { wrapper, draft }
}

describe('skill cards', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('uses the folder name for commands even when the displayed title differs', async () => {
    const { wrapper, draft } = mountPanel([role, reviewSkill])
    await flushPromises()
    expect(wrapper.get(byId('skill-edit-review')).text()).toContain('Review PR')
    mocks.copy.mockResolvedValueOnce(true).mockResolvedValueOnce(false)
    await wrapper.get(byId('skill-copy-review')).trigger('click')
    await flushPromises()
    expect(mocks.copy).toHaveBeenCalledWith('/skill review')
    expect(mocks.success).toHaveBeenCalledOnce()
    await wrapper.get(byId('skill-copy-review')).trigger('click')
    await flushPromises()
    expect(mocks.error).toHaveBeenCalledOnce()
    expect(draft.files).toEqual([role, reviewSkill])
    wrapper.unmount()
  })

  it('ignores Enter during text composition', async () => {
    const { wrapper, draft } = mountPanel([role])
    await flushPromises()
    await wrapper.get(byId('skill-add')).trigger('click')
    const dialog = wrapper.get('[role="dialog"]')
    expect(dialog.text()).not.toMatch(/skills\/|SKILL\.md|下一步填写/)
    expect(dialog.find('[data-icon="folder"]').exists()).toBe(false)
    const name = wrapper.get(byId('skill-name'))
    await name.setValue('review')
    await name.trigger('keydown', { key: 'Enter', isComposing: true })
    expect(draft.files).toEqual([role])
    await name.setValue('new-doc')
    await name.trigger('keydown', { key: 'Enter' })
    expect(draft.files[1]?.path).toBe('skills/new-doc/SKILL.md')
    wrapper.unmount()
  })

  it('prevents a new skill from overwriting a folder and only removes the chosen folder', async () => {
    const notes = { path: 'skills/docs/references/a.md', content: 'notes' }
    const { wrapper, draft } = mountPanel([role, notes])
    await wrapper.get(byId('skill-add')).trigger('click')
    await wrapper.get(byId('skill-name')).setValue('docs')
    expect(wrapper.get(byId('skill-create')).attributes('disabled')).toBeDefined()
    await wrapper.get(byId('skill-name')).setValue('doc')
    expect(wrapper.get('[role="dialog"]').findAll('input,textarea')).toHaveLength(1)
    await wrapper.get(byId('skill-create')).trigger('click')
    expect(draft.files[2]).toEqual({
      path: 'skills/doc/SKILL.md',
      content: '---\nname: "doc"\ndescription: "Use when the user asks for the doc skill."\n---\n# doc\n\n',
    })
    await wrapper.get(byId('skills-back')).trigger('click')
    expect(wrapper.get(byId('skill-grid')).text()).toContain('/skill doc')
    await wrapper.get(byId('skill-edit-doc')).trigger('click')
    await wrapper.get(byId('skill-delete')).trigger('click')
    await wrapper.get(byId('skill-remove')).trigger('click')
    expect(draft.files).toEqual([role, notes])
    wrapper.unmount()
  })

})

describe('skill folders', () => {
  const script = { path: 'skills/review/scripts/check.py', content: 'print(1)' }
  const other = { path: 'skills/reviewer/SKILL.md', content: '# Other' }

  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('keeps changes across file switches, moves a script and deletes only the selected file', async () => {
    const { wrapper, draft } = mountPanel([role, reviewSkill, other])
    const get = (id: string) => wrapper.get(byId(id))
    await get('skill-edit-review').trigger('click')
    expect(get('skill-files').text()).not.toContain('AGENTS.md')
    expect(wrapper.find(byId('skill-file-delete')).exists()).toBe(false)
    expect(wrapper.find(byId('skill-file-rename')).exists()).toBe(false)
    await get('skill-quick-scripts').trigger('click')
    expect((get('skill-file-path').element as HTMLInputElement).value).toBe('scripts/')
    expect(get('skill-file-submit').attributes('disabled')).toBeDefined()
    await get('skill-file-path').setValue('scripts/check.py')
    await get('skill-file-submit').trigger('click')
    await wrapper.get('textarea[data-lang="python"]').setValue(script.content)
    expect(draft.files.at(-1)).toEqual(script)
    await get('skill-path-SKILL.md').trigger('click')
    await get('skill-path-scripts').trigger('click')
    expect(wrapper.find(byId('skill-path-scripts/check.py')).exists()).toBe(false)
    await get('skill-path-scripts').trigger('click')
    await get('skill-path-scripts/check.py').trigger('click')
    expect(wrapper.get('textarea').element.value).toBe(script.content)
    await get('skill-file-rename').trigger('click')
    await get('skill-file-path').setValue('tools/nested/start.sh')
    await get('skill-file-submit').trigger('click')
    expect(wrapper.get('textarea[data-lang="shell"]').element).toHaveProperty('value', script.content)
    expect(draft.files.at(-1)?.path).toBe('skills/review/tools/nested/start.sh')
    await get('skill-file-delete').trigger('click')
    await get('skill-file-remove').trigger('click')
    expect(get('skill-path-SKILL.md').attributes('aria-current')).toBe('true')
    expect(draft.files).toEqual([role, reviewSkill, other])
    wrapper.unmount()
  })

  it('rejects navigation, duplicate paths, entry replacement and file/directory collisions', async () => {
    const files = [role, reviewSkill, script, other]
    const { wrapper, draft } = mountPanel(files)
    await wrapper.get(byId('skill-edit-review')).trigger('click')
    await wrapper.get(byId('skill-add-in-scripts')).trigger('click')
    const input = wrapper.get(byId('skill-file-path'))
    expect((input.element as HTMLInputElement).value).toBe('scripts/')
    for (const bad of ['/a', './a', '../reviewer/entry', 'a//b', 'a/../b', 'a /b', 'a\\b', 'C:/tmp', 'SKILL.md', 'SKILL.md/a', 'scripts', 'scripts/check.py', 'scripts/check.py/a']) {
      await input.setValue(bad)
      expect(wrapper.get(byId('skill-file-submit')).attributes('disabled'), bad).toBeDefined()
      await input.trigger('keydown.enter')
    }
    expect(draft.files).toEqual(files)
    await input.setValue('references/指南/使用说明.md')
    await input.trigger('keydown.enter')
    expect(draft.files.at(-1)?.path).toBe('skills/review/references/指南/使用说明.md')
    await wrapper.get(byId('skill-delete')).trigger('click')
    await wrapper.get(byId('skill-remove')).trigger('click')
    expect(draft.files).toEqual([role, other])
    wrapper.unmount()
  })

  it('keeps the draft unchanged on a bad batch, then allows a retry of the same files', async () => {
    const { wrapper, draft } = mountPanel([role, reviewSkill, script])
    const get = (id: string) => wrapper.get(byId(id))
    await get('skill-edit-review').trigger('click')
    const input = get('skill-upload-files')
    const text = new File(['hello'], 'text.txt')
    async function choose(files: File[]) {
      Object.defineProperty(input.element, 'files', { value: files, configurable: true })
      await input.trigger('change')
      await flushPromises()
    }
    await choose([text, new File(['do not replace'], 'SKILL.md')])
    expect(mocks.error).toHaveBeenCalledWith(expect.stringContaining('review/SKILL.md'))
    expect(draft.files).toEqual([role, reviewSkill, script])
    await choose([text, new File([new Uint8Array([0])], 'bad.bin')])
    expect(mocks.error).toHaveBeenCalledWith(expect.stringContaining('bad.bin'))
    expect(draft.files).toEqual([role, reviewSkill, script])
    await choose([text])
    expect(draft.files.at(-1)).toEqual({ path: 'skills/review/text.txt', content: 'hello' })
    expect(get('skill-path-text.txt').attributes('aria-current')).toBe('true')
    expect(mocks.success).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('does not append a pending upload to a deleted skill', async () => {
    const { wrapper, draft } = mountPanel([reviewSkill, other])
    const get = (id: string) => wrapper.get(byId(id))
    await get('skill-edit-review').trigger('click')
    const input = get('skill-upload-files')
    const file = new File(['read me'], 'notes.txt')
    let finish!: (buffer: ArrayBuffer) => void
    vi.spyOn(file, 'arrayBuffer').mockReturnValue(new Promise(resolve => { finish = resolve }))
    Object.defineProperty(input.element, 'files', { value: [file] })
    await input.trigger('change')
    await get('skill-delete').trigger('click')
    await get('skill-remove').trigger('click')
    finish(new ArrayBuffer(0))
    await flushPromises()
    expect(draft.files).toEqual([other])
    expect(mocks.success).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('imports UTF-8 text in the chosen directory and rejects binary and oversized files', async () => {
    const { wrapper, draft } = mountPanel([reviewSkill])
    await wrapper.get(byId('skill-edit-review')).trigger('click')
    const add = wrapper.get(byId('skill-file-add'))
    expect(wrapper.find(byId('skill-upload')).exists()).toBe(false)
    await add.trigger('click')
    expect(add.attributes('aria-expanded')).toBe('true')
    expect(wrapper.get(byId('skill-pick-files')).text()).toBe('上传文件')
    expect(wrapper.get(byId('skill-pick-folder')).text()).toBe('上传文件夹')
    await wrapper.get(byId('skill-pick-new')).trigger('click')
    expect(add.attributes('aria-expanded')).toBe('false')
    await wrapper.get(byId('skill-dir-assets')).trigger('click')
    const picker = wrapper.get(byId('skill-file-input'))
    async function choose(file: File) {
      Object.defineProperty(picker.element, 'files', { value: [file], configurable: true })
      await picker.trigger('change')
      await flushPromises()
    }
    for (const bytes of [new Uint8Array([0]), new Uint8Array([255]), new Uint8Array(512 * 1024 + 1)]) {
      await choose(new File([bytes], 'test.bin'))
      expect(wrapper.get(byId('skill-file-submit')).attributes('disabled')).toBeDefined()
      expect(wrapper.get('[role="alert"]').text()).toContain('UTF-8')
    }
    await choose(new File(['你好'], 'template.txt'))
    await wrapper.get(byId('skill-file-submit')).trigger('click')
    expect(draft.files).toEqual([reviewSkill, { path: 'skills/review/assets/template.txt', content: '你好' }])
    wrapper.unmount()
  })
})
