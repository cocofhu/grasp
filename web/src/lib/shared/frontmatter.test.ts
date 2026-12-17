import { describe, expect, it } from 'vitest'
import { buildFrontmatter, frontmatterTypeForPath, parseFrontmatter, updateFrontmatter } from './frontmatter'

describe('frontmatter', () => {
  it('parses rules frontmatter and body', () => {
    const text = '---\ndescription: hello\nalwaysApply: true\n---\n\n# Title\n'
    const { fm, body } = parseFrontmatter(text)
    expect(fm?.description).toBe('hello')
    expect(fm?.alwaysApply).toBe(true)
    expect(body).toBe('\n# Title\n')
  })

  it('builds skill frontmatter', () => {
    const built = buildFrontmatter({ name: 'commit', description: 'desc' }, 'skill')
    expect(built).toContain('name: "commit"')
    expect(built).toContain('description: "desc"')
  })

  it('detects path types', () => {
    expect(frontmatterTypeForPath('rules/foo.md')).toBe('rules')
    expect(frontmatterTypeForPath('skills/commit/SKILL.md')).toBe('skill')
    expect(frontmatterTypeForPath('other.md')).toBeNull()
  })

  it('escapes quotes and round-trips them', () => {
    const built = buildFrontmatter({ description: '使用 "严格" 模式 \\d', alwaysApply: true }, 'rules')
    expect(built).toContain('description: "使用 \\"严格\\" 模式 \\\\d"')
    expect(parseFrontmatter(built + 'body').fm?.description).toBe('使用 "严格" 模式 \\d')
    expect(parseFrontmatter("---\ndescription: 'it''s'\n---\n").fm?.description).toBe("it's")
  })
})

describe('updateFrontmatter', () => {
  it('keeps globs when the description changes', () => {
    const text = '---\ndescription: Vue 组件规范\nglobs: "**/*.vue"\nalwaysApply: false\n---\n组件使用 setup。\n'
    expect(updateFrontmatter(text, { description: '改过的描述', alwaysApply: false }, 'rules')).toBe(
      '---\ndescription: "改过的描述"\nglobs: "**/*.vue"\nalwaysApply: false\n---\n组件使用 setup。\n',
    )
  })

  it('keeps a multi-line paths list and does not add alwaysApply', () => {
    const text = '---\ndescription: API 规范\npaths:\n  - "src/api/**/*.ts"\n  - "server/**/*.go"\n---\n接口必须校验参数。\n'
    expect(updateFrontmatter(text, { description: '改过的描述', alwaysApply: false }, 'rules')).toBe(
      '---\ndescription: "改过的描述"\npaths:\n  - "src/api/**/*.ts"\n  - "server/**/*.go"\n---\n接口必须校验参数。\n',
    )
  })

  it('adds alwaysApply only when switched on', () => {
    const text = '---\ndescription: API\npaths:\n  - "src/**"\n---\nbody'
    expect(updateFrontmatter(text, { description: 'API', alwaysApply: true }, 'rules')).toBe(
      '---\ndescription: API\npaths:\n  - "src/**"\nalwaysApply: true\n---\nbody',
    )
  })

  it('replaces a multi-line value of a managed key as a whole', () => {
    const text = '---\ndescription: >-\n  old\n  text\n# keep me\nalwaysApply: true\n---\nbody'
    expect(updateFrontmatter(text, { description: 'new', alwaysApply: true }, 'rules')).toBe(
      '---\ndescription: "new"\n# keep me\nalwaysApply: true\n---\nbody',
    )
  })

  it('keeps extra skill fields', () => {
    const text = '---\nname: deploy\ndescription: 部署流程\nallowed-tools: Bash, Read\ndisable-model-invocation: true\n---\n正文\n'
    expect(updateFrontmatter(text, { name: 'deploy', description: '改过的描述' }, 'skill')).toBe(
      '---\nname: deploy\ndescription: "改过的描述"\nallowed-tools: Bash, Read\ndisable-model-invocation: true\n---\n正文\n',
    )
  })

  it('returns the text unchanged when nothing changed', () => {
    const text = "---\ndescription: 'same'\nalwaysApply: false\nunknown: [a, b]\n---\nbody"
    expect(updateFrontmatter(text, { description: 'same', alwaysApply: false }, 'rules')).toBe(text)
  })

  it('preserves CRLF line endings', () => {
    const text = '---\r\ndescription: a\r\nglobs: "*.ts"\r\n---\r\nbody\r\n'
    expect(updateFrontmatter(text, { description: 'b', alwaysApply: false }, 'rules')).toBe(
      '---\r\ndescription: "b"\r\nglobs: "*.ts"\r\n---\r\nbody\r\n',
    )
  })

  it('prepends frontmatter when the file has none', () => {
    expect(updateFrontmatter('body', { description: 'd', alwaysApply: true }, 'rules')).toBe(
      '---\ndescription: "d"\nalwaysApply: true\n---\nbody',
    )
  })
})
