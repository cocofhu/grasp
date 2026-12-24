import { catalogText } from '@/test/catalogText'
import { describe, expect, it } from 'vitest'
import { draftFromRepository, draftProblems, emptyDraft, inputFromDraft, isRepoUrl, repoNameFromUrl } from './repositoryForm'

describe('repositoryForm', () => {
  it('validates repo URLs and derives directory names', () => {
    expect(isRepoUrl('https://github.com/acme/app.git')).toBe(true)
    expect(isRepoUrl('git@github.com:acme/app.git')).toBe(true)
    expect(isRepoUrl('ssh://git@host:22/x/y.git')).toBe(true)
    expect(isRepoUrl('github.com/acme/app')).toBe(false)
    expect(repoNameFromUrl('https://github.com/acme/app.git/')).toBe('app')
    expect(repoNameFromUrl('git@github.com:acme/my-repo.git')).toBe('my-repo')
  })

  it('round-trips clone fields and drops retired runtime keys', () => {
    const raw = {
      id: 'p1',
      name: ' app ',
      description: 'demo',
      repoUrl: 'https://github.com/acme/app.git',
      defaultBranch: 'main',
      repoDirName: 'app',
      gitCredentialType: 'github_https',
      gitCredentialId: 'c1',
      sshHostsCredentialId: 'h1',
      env: { NODE_ENV: 'test' },
      credentialBindings: { NPM_TOKEN: 'c2' },
      credentialId: 'gh',
      commitName: ' Bot ',
      commitEmail: 'bot@example.com',
      createdAt: '',
      updatedAt: '',
    }
    const draft = draftFromRepository(raw)
    const body = inputFromDraft(draft)
    expect(body).toEqual({
      name: 'app',
      description: 'demo',
      repoUrl: 'https://github.com/acme/app.git',
      defaultBranch: 'main',
      repoDirName: 'app',
      credentialId: 'gh',
      commitName: 'Bot',
      commitEmail: 'bot@example.com',
    })
    // PUT replaces the record, so clearing a field must still send it.
    expect(inputFromDraft({ ...draft, credentialId: '', commitName: '', commitEmail: '' })).toMatchObject({ credentialId: '', commitName: '', commitEmail: '' })
    expect(body).not.toHaveProperty('gitCredentialType')
    expect(body).not.toHaveProperty('env')
    expect(body).not.toHaveProperty('credentialBindings')
    expect(draft).not.toHaveProperty('gitCredentialType')
  })

  it('lists draft problems before submit', () => {
    const d = emptyDraft()
    expect(draftProblems(d)).toEqual(['name', 'repoUrl'])
    d.name = 'x'
    d.repoUrl = 'https://h/x.git'
    d.defaultBranch = 'bad branch'
    d.repoDirName = '../up'
    expect(draftProblems(d)).toEqual(['branch', 'repoDir'])
    d.defaultBranch = ''
    d.repoDirName = 'app'
    expect(draftProblems(d)).toEqual([])
    d.commitName = 'Bot <bot>'
    d.commitEmail = 'not-an-email'
    expect(draftProblems(d)).toEqual(['commitName', 'commitEmail'])
    d.commitName = 'Bot'
    d.commitEmail = 'bot@example.com'
    expect(draftProblems(d)).toEqual([])
  })

  it('keeps the repository URL placeholder to a single HTTPS example', async () => {
    const zh = (await import('@/locales/zh-CN/pages.json')).default
    const en = (await import('@/locales/en/pages.json')).default
    expect(catalogText(zh, 'pages.repositories.form.repoUrlPlaceholder')).toBe('https://github.com/acme/app.git')
    expect(catalogText(en, 'pages.repositories.form.repoUrlPlaceholder')).toBe('https://github.com/acme/app.git')
    expect(catalogText(zh, 'pages.repositories.subtitle')).not.toMatch(/凭据|环境变量/)
    expect(catalogText(en, 'pages.repositories.subtitle')).not.toMatch(/credential|variable/i)
  })
})
