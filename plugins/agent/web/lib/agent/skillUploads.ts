import type { DraftFile } from './agentStudioDraft'
import { invalidSkillPath, skillNameError } from './agentSkills'

// Match the aggregate Agent file budget checked again before publishing.
const maxEntries = 4096
const maxBytes = 64 * 1024 * 1024

export function fitsAgentFiles(files: DraftFile[]) {
  if (files.length > maxEntries) return false
  const encoder = new TextEncoder()
  let total = 0
  for (const file of files) {
    total += encoder.encode(file.content).byteLength
    if (total > maxBytes) return false
  }
  return true
}

export type SkillUpload = { path: string; file: File }

export class SkillUploadError extends Error {
  constructor(readonly key: string, readonly path = '') {
    super(key)
  }
}

export async function readSkillText(file: File) {
  if (file.size > 512 * 1024) throw new Error()
  const content = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
  if (content.includes('\0')) throw new Error()
  return content
}

export function pickedFiles(files: FileList | File[]) {
  return Array.from(files, file => ({ path: file.webkitRelativePath || file.name, file }))
}

// A directory reader can return just the first 100 children. Only an empty page marks the end.
async function walk(entry: FileSystemEntry, prefix: string, out: SkillUpload[]) {
  if (out.length >= maxEntries) throw new SkillUploadError('uploadLimit')
  const path = prefix + entry.name
  if (entry.isDirectory) {
    const reader = (entry as FileSystemDirectoryEntry).createReader()
    for (;;) {
      const page = await new Promise<FileSystemEntry[]>((ok, fail) => reader.readEntries(ok, fail))
      if (!page.length) break
      for (const child of page) await walk(child, path + '/', out)
    }
  } else {
    const file = await new Promise<File>((ok, fail) => (entry as FileSystemFileEntry).file(ok, fail))
    out.push({ path, file })
  }
}

export async function droppedFiles(data: DataTransfer): Promise<SkillUpload[]> {
  // Capture all handles during the drop event, before the browser protects the data store.
  const items = Array.from(data.items || []).filter(item => item.kind === 'file')
  if (!items.length) return pickedFiles(data.files)
  const handles = items.map(item => item.webkitGetAsEntry?.() ?? item.getAsFile())
  const out: SkillUpload[] = []
  for (const handle of handles) {
    if (!handle) throw new SkillUploadError('readFailed')
    if ('isDirectory' in handle) await walk(handle, '', out)
    else out.push(...pickedFiles([handle]))
  }
  return out
}

// Validate against the latest draft only after all reads complete. Commit the batch in one update.
export function validateSkillFiles(files: DraftFile[], existing: DraftFile[], inSkill: boolean) {
  if (!files.length) throw new SkillUploadError('emptyUpload')
  const paths = new Set(existing.map(f => f.path))
  const dirs = new Set<string>()
  for (const { path } of existing) {
    for (let i = path.indexOf('/'); i !== -1; i = path.indexOf('/', i + 1)) dirs.add(path.slice(0, i))
  }
  const names = new Set<string>()
  for (const { path } of files) {
    const relative = path.slice('skills/'.length)
    const name = relative.split('/')[0]
    if (invalidSkillPath(relative)) throw new SkillUploadError('badUploadPath', relative)
    if (!inSkill && !names.has(name)) {
      if (!relative.includes('/')) throw new SkillUploadError('needSkillFolder', relative)
      const error = skillNameError(existing, name)
      if (error) throw new SkillUploadError(error === 'exists' ? 'uploadConflict' : 'badUploadPath', name)
      names.add(name)
    }
    if (paths.has(path) || dirs.has(path)) throw new SkillUploadError('uploadConflict', relative)
    for (let i = path.indexOf('/'); i !== -1; i = path.indexOf('/', i + 1)) {
      const dir = path.slice(0, i)
      if (paths.has(dir)) throw new SkillUploadError('uploadConflict', relative)
      dirs.add(dir)
    }
    paths.add(path)
  }
  for (const name of names) {
    if (!paths.has('skills/' + name + '/SKILL.md')) throw new SkillUploadError('needSkillFolder', name)
  }
  if (!fitsAgentFiles([...existing, ...files])) throw new SkillUploadError('uploadLimit')
  return [...names]
}

export async function readSkillFiles(uploads: SkillUpload[], prefix: string): Promise<DraftFile[]> {
  const files: DraftFile[] = []
  let bytes = 0
  for (const { file, path } of uploads) {
    if (invalidSkillPath(path)) throw new SkillUploadError('badUploadPath', path)
    bytes += file.size
    if (uploads.length > maxEntries || bytes > maxBytes) throw new SkillUploadError('uploadLimit')
    try {
      files.push({ path: prefix + path, content: await readSkillText(file) })
    } catch {
      throw new SkillUploadError('invalidUpload', path)
    }
  }
  return files
}
