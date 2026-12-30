// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { droppedFiles, pickedFiles, readSkillFiles, validateSkillFiles } from './skillUploads'

const draft = (...paths: string[]) => paths.map(path => ({ path: 'skills/' + path, content: '' }))
const entry = (name: string) => ({
  name, isDirectory: false,
  file: (resolve: (file: File) => void) => resolve(new File([name], name)),
})
function folder(name: string, ...pages: unknown[][]) {
  return {
    name, isDirectory: true,
    createReader: () => ({ readEntries: (next: (page: unknown[]) => void) => next(pages.shift() ?? []) }),
  }
}

describe('skill uploads', () => {
  it('captures dropped handles synchronously and reads every directory page, including nested directories', async () => {
    const tree = folder('reports', [folder('tests', [entry('a.txt')])], [entry('b.txt')])
    const getAsFile = vi.fn(() => new File(['c'], 'c.txt'))
    const source = droppedFiles({ items: [
      { kind: 'string' },
      { kind: 'file', webkitGetAsEntry: () => tree },
      { kind: 'file', webkitGetAsEntry: () => null, getAsFile },
    ] } as unknown as DataTransfer)
    expect(getAsFile).toHaveBeenCalledOnce()
    expect(await readSkillFiles(await source, 'skills/doc/')).toEqual([
      { path: 'skills/doc/reports/tests/a.txt', content: 'a.txt' },
      { path: 'skills/doc/reports/b.txt', content: 'b.txt' },
      { path: 'skills/doc/c.txt', content: 'c' },
    ])
  })

  it('supports plain FileLists and fails closed on unreadable dropped items', async () => {
    const file = new File(['内容'], '指南.md')
    const list = await droppedFiles({ files: [file] } as unknown as DataTransfer)
    expect(list).toEqual(pickedFiles([file]))
    await expect(droppedFiles({ items: [{ kind: 'file', getAsFile: () => null }] } as unknown as DataTransfer)).rejects.toThrow('readFailed')
    await expect(readSkillFiles([{ file, path: '../abc' }], 'skills/doc/')).rejects.toThrow('badUploadPath')
    await expect(readSkillFiles(Array(4097).fill(list[0]), 'skills/doc/')).rejects.toThrow('uploadLimit')
  })

  it('requires complete, distinct skill roots when importing into the list', () => {
    const upload = (...paths: string[]) => validateSkillFiles(draft(...paths), draft('old/data.md'), false)
    expect(upload('code/SKILL.md', 'code/extra', 'doc/intro.txt', 'doc/SKILL.md')).toEqual(['code', 'doc'])
    expect(() => upload()).toThrow('emptyUpload')
    expect(() => upload('old/SKILL.md')).toThrow('uploadConflict')
    expect(() => upload('bad name/SKILL.md')).toThrow('badUploadPath')
    expect(() => upload('SKILL.md')).toThrow('needSkillFolder')
    expect(() => upload('code/SKILL.md', 'doc/intro.txt')).toThrow('needSkillFolder')
  })

  it('detects file/directory collisions in either order and prevents replacing existing content', () => {
    const check = (...paths: string[]) => validateSkillFiles(draft(...paths), draft('doc/SKILL.md', 'doc/tools/a'), true)
    expect(check('doc/tools/b', 'doc/tools/c')).toEqual([])
    for (const paths of [['doc/a', 'doc/a'], ['doc/a', 'doc/a/b'], ['doc/a/b', 'doc/a'], ['doc/tools'], ['doc/SKILL.md'], ['doc/SKILL.md/a']]) {
      expect(() => check(...paths)).toThrow('uploadConflict')
    }
    expect(() => check('doc/.grasp-dir-placeholder')).toThrow('badUploadPath')
  })
})
