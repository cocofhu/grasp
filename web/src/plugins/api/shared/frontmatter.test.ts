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

  it.each([
    'Use when reviewing changes\r\n  that affect APIs.',
    '"Use when reviewing changes\r\n  that affect APIs."',
    "'Use when reviewing changes\r\n  that affect APIs.'",
    '>-\r\n  Use when reviewing changes\r\n  that affect APIs.',
  ])('replaces the full YAML scalar %s and keeps neighboring fields', old => {
    const prefix = '---\r\nname: review\r\ndescription: '
    const suffix = '\r\n# keep\r\nmetadata:\r\n  author: test\r\n---\r\n# Review'
    const text = prefix + old + suffix
    expect(parseFrontmatter(text).fm?.description).toBe('Use when reviewing changes that affect APIs.')
    const edited = updateFrontmatterField(text, 'description', 'Edited description.')
    expect(edited).toBe(prefix + '"Edited description."' + suffix)
    expect(parseFrontmatter(edited).fm?.description).toBe('Edited description.')
  })

  it.each(['old # keep', '|- # keep\n  old', '# keep'])('preserves comments in %s', old => {
    const header = '---\nname: demo\ndescription: '
    const end = '\nallowed-tools: Read\n---\n'
    const edited = updateFrontmatterField(header + old + end, 'description', 'new')
    expect(edited).toBe(header + '"new" # keep' + end)
  })

  it.each(['description: [a, b]', 'description: "broken', 'description: a\ndescription: b'])('leaves unsupported YAML to source editing', field => {
    const text = '---\nname: demo\n' + field + '\n---\nbody'
    expect(parseFrontmatter(text)).toEqual({ fm: null, body: text })
    expect(updateFrontmatterField(text, 'description', 'new')).toBe(text)
  })

  it('adds missing fields and supplies a discoverable description for new skills', () => {
    const text = '---\nname: demo\n---\n'
    expect(updateFrontmatterField(text, 'description', 'new')).toBe('---\nname: demo\ndescription: "new"\n---\n')
    expect(parseFrontmatter(buildFrontmatter({ name: 'demo' })).fm?.description).toContain('demo')
  })

  it('detects path types', () => {
    expect(isSkillMarkdown('rules/foo.md')).toBe(false)
    expect(isSkillMarkdown('skills/commit/SKILL.md')).toBe(true)
    expect(isSkillMarkdown('skills/commit/references/notes.md')).toBe(false)
    expect(isSkillMarkdown('AGENTS.md')).toBe(false)
  })
})
