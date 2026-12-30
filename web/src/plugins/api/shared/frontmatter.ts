export type FrontmatterFields = {
  description?: string
  name?: string
}

type ParsedFrontmatter = {
  fm: FrontmatterFields | null
  body: string
}

const FM_RE = /^---\r?\n([\s\S]*?)\r?\n---\r?\n([\s\S]*)$/

function parseValue(raw: string): string {
  const v = raw.trim()
  if (v.startsWith('"') && v.endsWith('"')) {
    try { return JSON.parse(v) } catch { return v.slice(1, -1) }
  }
  if (v.startsWith("'") && v.endsWith("'")) return v.slice(1, -1).replaceAll("''", "'")
  return v
}

export function parseFrontmatter(text: string): ParsedFrontmatter {
  const m = text.match(FM_RE)
  if (!m) return { fm: null, body: text }
  const fm: FrontmatterFields = {}
  const lines = m[1].split(/\r?\n/)
  for (let i = 0; i < lines.length; i++) {
    const kv = lines[i].match(/^(name|description):\s*(.*)$/)
    if (!kv) continue
    const block = /^[|>]/.test(kv[2])
    const val = block
      ? lines.slice(i + 1, blockEnd(lines, i)).map(line => line.trim()).join(kv[2][0] === '>' ? ' ' : '\n')
      : parseValue(kv[2])
    if (kv[1] === 'description') fm.description = val
    else if (kv[1] === 'name') fm.name = val
  }
  return { fm, body: m[2] }
}

function blockEnd(lines: string[], start: number) {
  let end = start + 1
  while (end < lines.length && (lines[end] === '' || /^\s/.test(lines[end]))) end++
  while (end > start + 1 && !lines[end - 1].trim()) end--
  return end
}

export function buildFrontmatter(fm: FrontmatterFields): string {
  return ['---', 'name: ' + JSON.stringify(fm.name || ''), 'description: ' + JSON.stringify(fm.description || ''), '---', ''].join('\n')
}

// Keep provider-specific metadata, comments and Markdown intact when using the form.
export function updateFrontmatterField(text: string, field: keyof FrontmatterFields, value: string): string {
  const match = text.match(FM_RE)
  if (!match) return text
  const newline = text.startsWith('---\r\n') ? '\r\n' : '\n'
  const lines = match[1].split(/\r?\n/)
  const next = field + ': ' + JSON.stringify(value)
  const start = lines.findIndex(line => line.startsWith(field + ':'))
  if (start === -1) lines.push(next)
  else {
    const end = /:\s*[|>]/.test(lines[start]) ? blockEnd(lines, start) : start + 1
    lines.splice(start, end - start, next)
  }
  return ['---', ...lines, '---', match[2]].join(newline)
}

export function isSkillMarkdown(path: string): boolean {
  return /^skills\/[^/]+\/SKILL\.md$/.test(path)
}

export function hasFrontmatter(text: string): boolean {
  return FM_RE.test(text)
}
