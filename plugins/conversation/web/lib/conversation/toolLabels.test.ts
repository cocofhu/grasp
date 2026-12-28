import { describe, expect, it } from 'vitest'
import { formatToolDuration, graspToolName, toolMeta } from './toolLabels'

describe('graspToolName', () => {
  it('strips agent prefixes but not partial words', () => {
    expect(graspToolName('workspace_create')).toBe('workspace_create')
    expect(graspToolName('mcp__grasp__workspace_create')).toBe('workspace_create')
    expect(graspToolName('grasp-tool.register_artifact')).toBe('register_artifact')
    expect(graspToolName('grasp: agent_handoff')).toBe('agent_handoff')
    expect(graspToolName('recreateworkspace_create')).toBe('')
    expect(graspToolName('Shell')).toBe('')
  })

  it('prefers the longest Grasp name', () => {
    expect(graspToolName('mcp__x__pin_artifact')).toBe('pin_artifact')
    expect(graspToolName('mcp__x__set_preview')).toBe('set_preview')
  })
})

describe('toolMeta', () => {
  it('maps registered tools and links artifacts by name', () => {
    expect(toolMeta({ title: 'workspace_create' })).toEqual({ labelKey: 'grasp.workspace_create', kind: 'mcp' })
    expect(toolMeta({ title: 'register_artifact', summary: 'a.md' }).artifact).toBe('a.md')
    expect(toolMeta({ title: 'register_artifact' }).artifact).toBeUndefined()
    expect(toolMeta({ title: 'pin_artifact', summary: 'demo.html' })).toEqual({ labelKey: 'grasp.pin_artifact', kind: 'artifact' })
    expect(toolMeta({ title: 'mcp__grasp-tool__send_artifact', summary: 'report.md' })).toEqual({ labelKey: 'grasp.send_artifact', kind: 'artifact' })
    expect(toolMeta({ title: 'set_preview' })).toEqual({ labelKey: 'grasp.set_preview', kind: 'preview', preview: true })
    expect(toolMeta({ title: 'get_history' }).kind).toBe('read')
  })

  it('recognises agent built-ins across spellings', () => {
    expect(toolMeta({ title: 'Bash' })).toEqual({ labelKey: 'shell', kind: 'shell' })
    expect(toolMeta({ title: 'read_file' }).labelKey).toBe('read')
    expect(toolMeta({ title: 'Get mcp tools' }).labelKey).toBe('mcpTools')
    expect(toolMeta({ title: 'StrReplace' }).kind).toBe('edit')
  })

  it('marks browser and desktop tools as computer use', () => {
    for (const title of ['Fill Form', 'Click', 'Take Screenshot', 'fill_form', 'mcp__chrome-devtools__navigate_page', 'chrome-devtools-take_snapshot', 'desktop.type_text', 'computer']) {
      expect(toolMeta({ title })).toEqual({ labelKey: '', kind: 'computer' })
    }
    expect(toolMeta({ title: 'mcp__files__move_file' }).kind).toBe('mcp')
    expect(toolMeta({ title: 'file_move' }).kind).toBe('other')
  })

  it('leaves unknown tools on their raw name', () => {
    expect(toolMeta({ title: 'mcp__other__thing' })).toEqual({ labelKey: '', kind: 'mcp' })
    expect(toolMeta({ title: 'whatever' })).toEqual({ labelKey: '', kind: 'other' })
  })
})

describe('formatToolDuration', () => {
  it.each([
    [undefined, ''],
    [999, ''],
    [1000, '1.0s'],
    [1550, '1.5s'],
    [42_400, '42s'],
    [60_000, '1m'],
    [125_000, '2m 5s'],
    [3_600_000, '1h'],
    [3_900_000, '1h 5m'],
  ])('%s ms -> %s', (ms, want) => {
    expect(formatToolDuration(ms)).toBe(want)
  })
})
