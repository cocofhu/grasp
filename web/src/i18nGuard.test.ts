// @vitest-environment node
import { readdirSync, readFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import { repo, sourceRoots, omittedOwner } from '@/test/sourceRoots'
import ts from 'typescript'
import { parse as parseSfc } from '@vue/compiler-sfc'
import { describe, expect, it } from 'vitest'
import allowlist from './i18nGuard.allowlist.json'

// UI copy lives in src/locales. Chinese text anywhere else in shipped code is
// either an untranslated string or data the allowlist names with a reason.

const HAN = /\p{Script=Han}/u
const SKIPPED_DIRS = new Set(['locales', '__fixtures__', 'node_modules'])

/** literals ["*"] allows a whole file: bilingual data such as the overlay's own strings. */
type Allowed = Record<string, { reason: string; literals: string[] }>

function sourceFiles(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name)
    if (entry.isDirectory()) return SKIPPED_DIRS.has(entry.name) ? [] : sourceFiles(path)
    const shipped = /\.(ts|vue)$/.test(entry.name) && !/\.(test|spec)\.ts$|\.d\.ts$/.test(entry.name)
    return shipped ? [path] : []
  })
}

/** String, template and regex literals of a script or expression. */
function scriptLiterals(code: string, name = 'x.ts'): string[] {
  const out: string[] = []
  const visit = (node: ts.Node) => {
    if (ts.isStringLiteralLike(node) || ts.isTemplateLiteralToken(node) || ts.isJsxText(node)) out.push(node.text)
    else if (node.kind === ts.SyntaxKind.RegularExpressionLiteral) out.push(node.getText())
    ts.forEachChild(node, visit)
  }
  visit(ts.createSourceFile(name, code, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS))
  return out
}

type TemplateNode = {
  type: number
  content?: string | { content?: string }
  props?: { type: number; value?: { content: string }; exp?: { content: string } }[]
  children?: TemplateNode[]
  branches?: TemplateNode[]
}

/** Text, static attributes and bound expressions of a template; comments skipped. */
function templateLiterals(node: TemplateNode, out: string[] = []): string[] {
  if (node.type === 2 && typeof node.content === 'string') out.push(node.content.trim())
  if (node.type === 5 && typeof node.content === 'object' && node.content.content) out.push(...scriptLiterals(`(${node.content.content})`))
  for (const prop of node.props ?? []) {
    if (prop.type === 6 && prop.value) out.push(prop.value.content)
    if (prop.type === 7 && prop.exp?.content) out.push(...scriptLiterals(`(${prop.exp.content})`))
  }
  for (const child of [...(node.children ?? []), ...(node.branches ?? [])]) templateLiterals(child, out)
  return out
}

function literals(path: string): string[] {
  const code = readFileSync(path, 'utf8')
  if (path.endsWith('.ts')) return scriptLiterals(code, path)
  const { descriptor } = parseSfc(code, { filename: path })
  const scripts = [descriptor.script, descriptor.scriptSetup].flatMap((block) => (block ? scriptLiterals(block.content) : []))
  const template = descriptor.template?.ast ? templateLiterals(descriptor.template.ast as unknown as TemplateNode) : []
  return [...scripts, ...template]
}

describe('i18n guard', () => {
  const allowed = allowlist as Allowed
  const found = new Map<string, string[]>()
  for (const path of sourceRoots.flatMap(sourceFiles)) {
    const chinese = literals(path).filter((text) => HAN.test(text))
    if (chinese.length) found.set(relative(repo, path).split('\\').join('/'), chinese)
  }

  it('keeps Chinese out of shipped code outside src/locales', () => {
    const offenders: string[] = []
    for (const [file, texts] of found) {
      const ok = new Set(allowed[file]?.literals ?? [])
      if (ok.has('*')) continue
      for (const text of texts) if (!ok.has(text)) offenders.push(`${file}: ${JSON.stringify(text)}`)
    }
    expect(offenders, 'move UI copy to src/locales, or allowlist data with a reason').toEqual([])
  })

  it('allowlists only literals that still exist, each with a reason', () => {
    const stale: string[] = []
    for (const [file, entry] of Object.entries(allowed)) {
      expect(entry.reason.trim(), file).not.toBe('')
      if (omittedOwner(file)) continue
      const present = new Set(found.get(file) ?? [])
      if (entry.literals.includes('*')) {
        if (!present.size) stale.push(`${file}: *`)
        continue
      }
      for (const text of entry.literals) if (!present.has(text)) stale.push(`${file}: ${JSON.stringify(text)}`)
    }
    expect(stale).toEqual([])
  })
})
