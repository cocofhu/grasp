import { describe, expect, it } from 'vitest'
import { buildFrontmatter, isSkillMarkdown, parseFrontmatter, updateFrontmatterField } from './frontmatter'

describe('frontmatter', () => {
  it('parses skill frontmatter and body', () => {
    const text = '---\ndescription: hello\nname: demo\n---\n\n# Title\n'
    const { fm, body } = parseFrontmatter(text)
    expect(fm?.description).toBe('hello')
    expect(fm?.name).toBe('demo')
    expect(body).toBe('\n# Title\n')
  })

  it('builds skill frontmatter', () => {
    const built = buildFrontmatter({ name: 'commit', description: 'desc' })
    expect(built).toContain('name: "commit"')
    expect(built).toContain('description: "desc"')
  })

  it('edits one field without erasing provider metadata or the body', () => {
    const text = '---\r\nname: demo\r\n# Note\r\nmetadata:\r\n  version: 2\r\ndescription: |\r\n  old\r\n  content\r\n---\r\n\r\n# Demo\r\n'
    const description = 'a "description"\nnext line'
    expect(parseFrontmatter(text).fm?.description).toBe('old\ncontent')
    const edited = updateFrontmatterField(text, 'description', description)
    expect(edited).toBe(text.replace('description: |\r\n  old\r\n  content', 'description: ' + JSON.stringify(description)))
    expect(parseFrontmatter(edited).fm).toEqual({ name: 'demo', description })
  })

  it('detects path types', () => {
    expect(isSkillMarkdown('rules/foo.md')).toBe(false)
    expect(isSkillMarkdown('skills/commit/SKILL.md')).toBe(true)
    expect(isSkillMarkdown('skills/commit/references/notes.md')).toBe(false)
    expect(isSkillMarkdown('AGENTS.md')).toBe(false)
  })
})
