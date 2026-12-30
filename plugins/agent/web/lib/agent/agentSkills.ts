import { parseFrontmatter } from '@/plugins/api/shared/frontmatter'
import type { DraftFile } from './agentStudioDraft'

export const instructionsPath = 'AGENTS.md'

export const skillFolders = [
  { dir: 'scripts/', label: 'scripts', icon: 'terminal' },
  { dir: 'references/', label: 'references', icon: 'doc' },
  { dir: 'assets/', label: 'assets', icon: 'layers' },
] as const

// Resolve relative Markdown references without navigating away from an unsaved draft.
export function skillLinkPath(current: string, href: string) {
  const parts = current.split('/').slice(0, -1)
  try {
    for (const part of decodeURIComponent(href.split(/[?#]/, 1)[0]).split('/')) {
      if (part === '..') {
        if (!parts.length) return ''
        parts.pop()
      } else if (part && part !== '.') parts.push(part)
    }
    return parts.join('/')
  } catch {
    return ''
  }
}

export function isSkillName(name: string) {
  return !!name && name !== '.' && !name.includes('..') && !/[\s/\\\p{Cc}]/u.test(name)
}

export function skillNameError(files: DraftFile[], name: string) {
  if (!isSkillName(name)) return 'invalid'
  const dir = 'skills/' + name
  if (files.some(f => f.path === 'skills' || f.path === dir || f.path.startsWith(dir + '/'))) return 'exists'
  return ''
}

export function skillEntries(files: DraftFile[]) {
  const folders = new Map<string, DraftFile[]>()
  for (const file of files) {
    const name = /^skills\/([^/]+)\/.+/.exec(file.path)?.[1]
    if (!name || !isSkillName(name)) continue
    const folder = folders.get(name)
    if (folder) folder.push(file)
    else folders.set(name, [file])
  }
  return Array.from(folders).flatMap(([name, files]) => {
    const root = 'skills/' + name + '/'
    const file = files.find(f => f.path === root + 'SKILL.md')
    if (!file) return []
    const { fm } = parseFrontmatter(file.content)
    return [{ name, title: fm?.name?.trim() || name, description: fm?.description?.trim() || '', root, file, files }]
  }).sort((a, b) => a.name.localeCompare(b.name))
}

export type SkillEntry = ReturnType<typeof skillEntries>[number]

export function invalidSkillPath(relative: string) {
  return !relative || relative.includes('..') || /[\\\p{Cc}]|^[a-z]:/iu.test(relative)
    || relative.split('/').some(part => !part || part === '.' || part === '.grasp-dir-placeholder' || part.trim() !== part)
}

// Paths are relative to one skill. A file cannot double as a directory.
export function skillPathError(entry: SkillEntry, relative: string, source?: string) {
  if (invalidSkillPath(relative)) return 'pages.agentStudio.library.invalidPath'
  const target = entry.root + relative
  if (entry.files.some(file => file.path !== source && (
    file.path === target || file.path.startsWith(target + '/') || target.startsWith(file.path + '/')
  ))) return 'pages.agentStudio.library.pathConflict'
  return ''
}
