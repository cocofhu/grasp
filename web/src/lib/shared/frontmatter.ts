export type FrontmatterType = 'rules' | 'skill'

export type FrontmatterFields = {
  description?: string
  alwaysApply?: boolean
  name?: string
}

type ParsedFrontmatter = {
  fm: FrontmatterFields | null
  body: string
}

const FM_RE = /^---\r?\n([\s\S]*?)\r?\n---\r?\n([\s\S]*)$/
const KEY_RE = /^([A-Za-z_][\w-]*):(?:\s|$)/

function unquote(v: string): string {
  if (v.length >= 2 && v.startsWith('"') && v.endsWith('"')) {
    try {
      return JSON.parse(v) as string
    } catch {
      return v.slice(1, -1)
    }
  }
  if (v.length >= 2 && v.startsWith("'") && v.endsWith("'")) return v.slice(1, -1).replace(/''/g, "'")
  return v
}

function parseValue(raw: string): string | boolean {
  const v = raw.trim()
  if (v === 'true') return true
  if (v === 'false') return false
  return unquote(v)
}

export function parseFrontmatter(text: string): ParsedFrontmatter {
  const m = text.match(FM_RE)
  if (!m) return { fm: null, body: text }
  const fm: FrontmatterFields = {}
  for (const line of m[1].split('\n')) {
    const kv = line.replace(/\r$/, '').match(/^(\w+):\s*(.*)$/)
    if (!kv) continue
    const val = parseValue(kv[2])
    if (kv[1] === 'alwaysApply') fm.alwaysApply = val === true
    else if (kv[1] === 'description') fm.description = String(val)
    else if (kv[1] === 'name') fm.name = String(val)
  }
  return { fm, body: m[2] }
}

// JSON strings are valid YAML double-quoted scalars, so quotes, backslashes
// and newlines in user input stay escaped.
function formatValue(value: string | boolean): string {
  return typeof value === 'boolean' ? String(value) : JSON.stringify(value)
}

function managedFields(fm: FrontmatterFields, type: FrontmatterType): [keyof FrontmatterFields, string | boolean][] {
  if (type === 'skill') return [['name', fm.name || ''], ['description', fm.description || '']]
  return [['description', fm.description || ''], ['alwaysApply', !!fm.alwaysApply]]
}

export function buildFrontmatter(fm: FrontmatterFields, type: FrontmatterType): string {
  const lines = ['---']
  for (const [key, value] of managedFields(fm, type)) lines.push(`${key}: ${formatValue(value)}`)
  lines.push('---', '')
  return lines.join('\n')
}

type KeyBlock = { key: string; start: number; end: number }

// A top-level key owns the indented and list lines after it, so multi-line
// values such as `paths:` lists are replaced or kept as a whole.
function keyBlocks(lines: string[]): KeyBlock[] {
  const blocks: KeyBlock[] = []
  for (let i = 0; i < lines.length; i++) {
    const m = lines[i].match(KEY_RE)
    if (!m) continue
    let end = i + 1
    while (end < lines.length && /^(\s|-|$)/.test(lines[end])) end++
    while (end > i + 1 && lines[end - 1].trim() === '') end--
    blocks.push({ key: m[1], start: i, end })
    i = end - 1
  }
  return blocks
}

/**
 * Applies the form fields to `text`, rewriting only the managed keys whose
 * value changed. Every other line (globs, paths, unknown keys, comments) is
 * kept verbatim; a missing key is added only when it carries a non-default value.
 */
export function updateFrontmatter(text: string, fm: FrontmatterFields, type: FrontmatterType): string {
  const m = text.match(FM_RE)
  if (!m) return buildFrontmatter(fm, type) + text
  const eol = text.includes('\r\n') ? '\r\n' : '\n'
  const lines = m[1].split(/\r?\n/)
  const current = parseFrontmatter(text).fm ?? {}
  const blocks = keyBlocks(lines)
  const replace = new Map<number, KeyBlock & { line: string }>()
  const append: string[] = []
  for (const [key, value] of managedFields(fm, type)) {
    const before = key === 'alwaysApply' ? !!current.alwaysApply : current[key] || ''
    if (value === before) continue
    const line = `${key}: ${formatValue(value)}`
    const block = blocks.find((b) => b.key === key)
    if (block) replace.set(block.start, { ...block, line })
    else if (value !== '' && value !== false) append.push(line)
  }
  if (replace.size === 0 && append.length === 0) return text
  const out: string[] = []
  for (let i = 0; i < lines.length; i++) {
    const r = replace.get(i)
    if (!r) {
      out.push(lines[i])
      continue
    }
    out.push(r.line)
    i = r.end - 1
  }
  out.push(...append)
  return ['---', ...out, '---', ''].join(eol) + m[2]
}

export function frontmatterTypeForPath(path: string): FrontmatterType | null {
  if (path.startsWith('rules/') && path.endsWith('.md')) return 'rules'
  if (path.includes('skills/') && path.endsWith('.md')) return 'skill'
  return null
}

export function hasFrontmatter(text: string): boolean {
  return FM_RE.test(text)
}
