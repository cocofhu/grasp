import { isMap, isScalar, parseDocument } from 'yaml'

export type FrontmatterFields = {
  description?: string
  name?: string
}

type ParsedFrontmatter = {
  fm: FrontmatterFields | null
  body: string
}

const FM_RE = /^(---\r?\n)([\s\S]*?)(\r?\n---(?:\r?\n|$))([\s\S]*)$/

// Keep the exact source ranges. Never expand aliases or serialize the whole
// document just to change one field. Unsupported headers stay in source mode.
function readHeader(text: string) {
  const match = text.match(FM_RE)
  if (!match) return null
  const [, opening, header, , body] = match
  const doc = parseDocument(header, { schema: 'failsafe', prettyErrors: false })
  const map = doc.contents
  if (doc.errors.length || !isMap(map) || map.flow) return null
  const fm: FrontmatterFields = {}
  const ranges: Partial<Record<keyof FrontmatterFields, [number, number]>> = {}
  for (const field of ['name', 'description'] as const) {
    if (!map.has(field)) continue
    const node: unknown = map.get(field, true)
    if (!isScalar(node) || !node.range || node.tag || node.anchor || typeof node.value !== 'string') return null
    const [start, end] = node.range
    ranges[field] = [start, end]
    fm[field] = node.type === 'BLOCK_FOLDED' || node.type === 'BLOCK_LITERAL'
      ? node.value.replace(/\n$/, '') : node.value
  }
  return { fm, body, header, opening, ranges }
}

export function parseFrontmatter(text: string): ParsedFrontmatter {
  const parsed = readHeader(text)
  if (!parsed) return { fm: null, body: text }
  return { fm: parsed.fm, body: parsed.body }
}

export function buildFrontmatter(fm: FrontmatterFields): string {
  const name = fm.name || ''
  const description = fm.description ?? (name ? `Use when the user asks for the ${name} skill.` : '')
  return ['---', 'name: ' + JSON.stringify(name), 'description: ' + JSON.stringify(description), '---', ''].join('\n')
}

// Preserve neighboring metadata, comments and the original line endings.
export function updateFrontmatterField(text: string, field: keyof FrontmatterFields, value: string): string {
  const parsed = readHeader(text)
  if (!parsed) return text
  const { header, opening, ranges } = parsed
  const range = ranges[field]
  const next = JSON.stringify(value)
  if (!range) {
    const end = opening.length + header.length
    return text.slice(0, end) + opening.slice(3) + field + ': ' + next + text.slice(end)
  }
  const [start, end] = range
  const old = header.slice(start, end)
  // A block's range includes its header comment and final line break.
  const comment = old.match(/^[|>][+\d-]*([ \t]+#[^\r\n]*)/)?.[1] ?? ''
  const suffix = old.match(/(?:\r?\n)+$/)?.[0] ?? ''
  const before = header[start - 1] === ':' ? ' ' : ''
  const after = !old && header[end] === '#' ? ' ' : ''
  return text.slice(0, opening.length + start) + before + next + comment + suffix + after + text.slice(opening.length + end)
}

export function isSkillMarkdown(path: string): boolean {
  return /^skills\/[^/]+\/SKILL\.md$/.test(path)
}

export function hasFrontmatter(text: string): boolean {
  return FM_RE.test(text)
}
