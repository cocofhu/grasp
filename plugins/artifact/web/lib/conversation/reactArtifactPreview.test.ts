// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { selectedPlugins } from '@/plugins/api/product'
import type { Artifact } from '@/plugins/api/shared/types'
import {
  REACT_STAGE_TAB_GRID,
  REACT_STAGE_TAB_NOVNC,
  artifactFingerprint,
  buildStageCardThumb,
  buildArtifactVersionChoices,
  loadStageOpenState,
  restoreStageOpenState,
  saveStageOpenState,
  shouldActivatePinnedPreview,
  artifactKindLabelKey,
  artifactRevision,
  closeStagePreviewTab,
  findArtifactByName,
  openStagePreviewTab,
  previewTabId,
  resolveEffectivePreviewPin,
  resolveStageRemoteKind,
  wantsTextSummaryThumb,
  isIdleStageTab,
  shouldFocusPinnedOrAutoTab,
  markStageTabUnread,
  clearStageTabUnread,
} from './reactArtifactPreview'

function art(partial: Partial<Artifact> & Pick<Artifact, 'id' | 'name'>): Artifact {
  return {
    kind: 'html',
    sessionId: 'r1',
    sizeBytes: 10,
    createdAt: '2026-08-01T00:00:00Z',
    ...partial,
  }
}

describe('reactArtifactPreview helpers', () => {
  it('treats missing revision as v1 and increments from stored values', () => {
    expect(artifactRevision(undefined)).toBe(1)
    expect(artifactRevision({ revision: 0 })).toBe(1)
    expect(artifactRevision({ revision: 3 })).toBe(3)
  })

  it('finds artifacts by name and fingerprints identity+version', () => {
    const a = art({ id: 'a1', name: 'page.html', revision: 2, updatedAt: 't2', sizeBytes: 8 })
    expect(findArtifactByName([a], 'page.html')?.id).toBe('a1')
    expect(findArtifactByName([a], 'missing')).toBeNull()
    expect(artifactFingerprint(a)).toBe('a1:t2:2:8:')
  })

  it('opens only explicit pins present in the session', () => {
    const page = art({ id: 'a', name: 'report.html', kind: 'html' })
    const internal = art({ id: 'b', name: 'report.page.html', kind: 'html' })
    const artifacts = [page, internal]
    expect(resolveEffectivePreviewPin({ artifacts })).toBeNull()
    expect(resolveEffectivePreviewPin({ artifacts, previewArtifact: { artifactId: 'report.html' } })).toBeNull()
    const pin = { artifactId: 'a', revision: 1 }
    expect(resolveEffectivePreviewPin({ artifacts, previewArtifact: pin })).toEqual(pin)
    expect(resolveEffectivePreviewPin({ artifacts, previewArtifact: { artifactId: ' a ' } })).toBeNull()
  })

  it('keeps exact artifact names for named links while tabs and unread marks use IDs', () => {
    const name = ' report.html '
    const plain = 'report.html'
    const artifacts = [art({ id: 'old', name: plain }), art({ id: 'new', name })]
    expect(findArtifactByName(artifacts, name)?.id).toBe('new')
    expect(openStagePreviewTab(['old'], 'new')).toEqual(['old', 'new'])
    const marks = markStageTabUnread({ old: 'new' }, 'new', 'updated')
    expect(marks).toEqual({ old: 'new', new: 'updated' })
    expect(clearStageTabUnread(marks, 'new')).toEqual({ old: 'new' })
  })

  it('maps kind to i18n keys', () => {
    expect(artifactKindLabelKey('html')).toContain('kindHtml')
    expect(artifactKindLabelKey('unknown')).toContain('kindFile')
  })

  it('builds version choices from archived snapshots plus the live revision', () => {
    const archived = [
      { artifactId: 'live', revision: 1, sizeBytes: 8, createdAt: 't1' },
      { artifactId: 'live', revision: 2, sizeBytes: 9, createdAt: 't2' },
    ]
    const choices = buildArtifactVersionChoices(3, archived)
    expect(choices).toEqual([
      { index: 1, revision: 1, latest: false, available: true },
      { index: 2, revision: 2, latest: false, available: true },
      { index: 3, revision: 3, latest: true, available: true },
    ])
    expect(buildArtifactVersionChoices(1, [])).toEqual([
      { index: 1, revision: 1, latest: true, available: true },
    ])
    expect(buildArtifactVersionChoices(2, [{ artifactId: 'x', revision: 2, sizeBytes: 1, createdAt: 't' }])).toEqual([
      { index: 2, revision: 2, latest: true, available: true },
    ])
    expect(buildArtifactVersionChoices(1, { items: [] } as unknown as [])).toEqual([
      { index: 1, revision: 1, latest: true, available: true },
    ])
  })

  it('resolves remoteKind with explicit override over sandbox default', () => {
    expect(resolveStageRemoteKind({ sessionId: 'r' })).toBe('sandbox')
    expect(resolveStageRemoteKind({ sessionId: 'r', inlineContent: true })).toBe('off')
    expect(resolveStageRemoteKind({ sessionId: 'r', remoteKind: 'app' })).toBe('app')
    expect(resolveStageRemoteKind({ inlineContent: true, remoteKind: 'sandbox' })).toBe('sandbox')
    expect(resolveStageRemoteKind({})).toBe('off')
  })

  it('opens preview tabs without replacing already-open ones', () => {
    expect(openStagePreviewTab([], 'a.html')).toEqual(['a.html'])
    expect(openStagePreviewTab(['a.html'], 'b.md')).toEqual(['a.html', 'b.md'])
    expect(openStagePreviewTab(['a.html', 'b.md'], 'a.html')).toEqual(['a.html', 'b.md'])
    expect(closeStagePreviewTab(['a.html', 'b.md'], 'a.html')).toEqual(['b.md'])
  })

  it('keeps unread marks and idle focus helpers for auto-pin (g1.3 / g2.1)', () => {
    expect(isIdleStageTab(REACT_STAGE_TAB_GRID)).toBe(true)
    expect(isIdleStageTab(previewTabId('plan.json'))).toBe(false)
    expect(isIdleStageTab(REACT_STAGE_TAB_NOVNC)).toBe(false)
    expect(shouldFocusPinnedOrAutoTab({ userMoved: false, activeTab: previewTabId('a') })).toBe(true)
    expect(
      shouldFocusPinnedOrAutoTab({
        userMoved: true,
        activeTab: REACT_STAGE_TAB_GRID,
        onlyIdle: true,
      }),
    ).toBe(true)
    expect(
      shouldFocusPinnedOrAutoTab({
        userMoved: false,
        activeTab: previewTabId('a'),
        onlyIdle: true,
      }),
    ).toBe(false)
    expect(
      shouldFocusPinnedOrAutoTab({
        userMoved: true,
        activeTab: previewTabId('a'),
      }),
    ).toBe(false)
    let marks = markStageTabUnread({}, 'plan.json', 'new')
    marks = markStageTabUnread(marks, 'plan.json', 'updated')
    expect(marks['plan.json']).toBe('new')
    marks = markStageTabUnread(marks, 'research.json', 'updated')
    expect(marks['research.json']).toBe('updated')
    marks = clearStageTabUnread(marks, 'plan.json')
    expect(marks['plan.json']).toBeUndefined()
  })

  it('activates a pin on arrival or a change of ID or revision, ignoring equivalent refreshes', () => {
    const pin = { artifactId: 'page', revision: 1 }
    expect(shouldActivatePinnedPreview(null)).toBe(false)
    expect(shouldActivatePinnedPreview(pin)).toBe(true)
    expect(shouldActivatePinnedPreview(pin, null)).toBe(true)
    expect(shouldActivatePinnedPreview(pin, { ...pin })).toBe(false)
    expect(shouldActivatePinnedPreview(pin, { artifactId: 'page' })).toBe(true)
    expect(shouldActivatePinnedPreview(pin, { artifactId: 'page', revision: 2 })).toBe(true)
    expect(shouldActivatePinnedPreview(pin, { artifactId: 'other', revision: 1 })).toBe(true)
  })

  it('refuses to resolve an ambiguous name to a single artifact', () => {
    expect(findArtifactByName([art({ id: 'a', name: 'page.html' }), art({ id: 'b', name: 'page.html' })], 'page.html')).toBeNull()
  })

  it('parses JSON root title/summary and falls back when missing', () => {
    const thumb = (body: string) => buildStageCardThumb({ kind: 'json', name: 'notes.json' }, body)
    expect(thumb('{"title":"调研标题","summary":"一段摘要","extra":1}')).toEqual({
      kind: 'text', title: '调研标题', summary: '一段摘要',
    })
    expect(thumb('{"title":"仅标题"}')).toEqual({ kind: 'text', title: '仅标题', summary: '' })
    expect(thumb('{"summary":"仅摘要"}')).toEqual({ kind: 'text', title: '', summary: '仅摘要' })
    expect(thumb('{"name":"nope"}')).toBeNull()
    expect(thumb('not-json')).toBeNull()
    expect(thumb('')).toBeNull()
  })

  it('extracts visual HTML title/summary from title/h1 and meta/banner', () => {
    const thumb = (body: string) => buildStageCardThumb({ kind: 'html', name: 'demo.html' }, body)
    const html =
      '<!doctype html><html><head><title>Grasp · Demo</title>' +
      '<meta name="description" content="meta 摘要"/>' +
      '</head><body><div class="banner"><h1>主标题</h1><p>banner 段落</p></div></body></html>'
    expect(thumb(html)).toEqual({
      kind: 'text',
      title: 'Grasp · Demo',
      summary: 'meta 摘要',
    })
    const noMeta =
      '<html><body><div class="banner"><h1>会话产物</h1><p>简短的描述</p></div></body></html>'
    expect(thumb(noMeta)).toEqual({
      kind: 'text',
      title: '会话产物',
      summary: '简短的描述',
    })
    expect(thumb('<html><body><div>x</div></body></html>')?.kind).toBe('html')
    expect(thumb('<title>A &amp;lt; B &amp; C</title>')).toEqual({
      kind: 'text',
      title: 'A &lt; B & C',
      summary: '',
    })
  })

  it('builds summary thumbs by kind and HTML thumbs when no summary exists', () => {
    expect(wantsTextSummaryThumb({ kind: 'json', name: 'research.json' })).toBe(true)
    expect(wantsTextSummaryThumb({ kind: 'html', name: 'page.html' })).toBe(true)
    expect(wantsTextSummaryThumb({ kind: 'html', name: 'brand-row-preview.html' })).toBe(true)
    expect(
      buildStageCardThumb(
        { kind: 'json', name: 'research.json' },
        JSON.stringify({ title: 'T', summary: 'S' }),
      ),
    ).toEqual({ kind: 'text', title: 'T', summary: 'S' })
    expect(
      buildStageCardThumb(
        { kind: 'html', name: 'page.html' },
        '<html><head><title>视觉</title></head><body><p>摘要行</p></body></html>',
      ),
    ).toEqual({ kind: 'text', title: '视觉', summary: '摘要行' })
    expect(
      buildStageCardThumb({ kind: 'html', name: 'demo.html' }, '<html>thumb</html>'),
    ).toEqual({ kind: 'html', html: '<html>thumb</html>' })
    expect(buildStageCardThumb({ kind: 'json', name: 'research.json' }, '{}')).toBeNull()
  })

  describe('stage open-state sessionStorage', () => {
    it('restores the exact tab and its name from session storage', () => {
      const id = 'ss-unit-run-exact'
      const name = ' report.html '
      const state = { openIds: ['report.html', name], activeTab: previewTabId(name), novncOpen: false }
      sessionStorage.setItem('grasp.reactStageOpen:' + id, JSON.stringify(state))
      expect(restoreStageOpenState(loadStageOpenState(id), state.openIds)).toEqual(state)
    })

    it('persists and restores openIds + activeTab under the session id', () => {
      saveStageOpenState('ss-unit-run', {
        openIds: ['page.html', 'research.json'],
        activeTab: previewTabId('research.json'),
        novncOpen: false,
      })
      expect(sessionStorage.getItem('grasp.reactStageOpen:ss-unit-run')).toBeTruthy()
      expect(loadStageOpenState('ss-unit-run')).toEqual({
        openIds: ['page.html', 'research.json'],
        activeTab: previewTabId('research.json'),
        novncOpen: false,
      })
      expect(loadStageOpenState('other')).toBeNull()
      expect(loadStageOpenState('')).toBeNull()
    })

    it('skips gone artifacts and recalculates the active tab', () => {
      const saved = {
        openIds: ['page.html', 'gone.json', 'research.json'],
        activeTab: previewTabId('gone.json'),
        novncOpen: false,
      }
      expect(restoreStageOpenState(saved, ['page.html', 'research.json'])).toEqual({
        openIds: ['page.html', 'research.json'],
        activeTab: previewTabId('research.json'),
        novncOpen: false,
      })
      expect(restoreStageOpenState(saved, [])).toEqual({
        openIds: ['page.html', 'gone.json', 'research.json'],
        activeTab: previewTabId('gone.json'),
        novncOpen: false,
      })
      expect(
        restoreStageOpenState(
          { openIds: [], activeTab: REACT_STAGE_TAB_GRID, novncOpen: false },
          ['page.html'],
        ),
      ).toBeNull()
    })

    it('treats an empty saved tab as the artifact grid', () => {
      expect(
        restoreStageOpenState({ openIds: [], activeTab: '', novncOpen: false }, ['page.html']),
      ).toBeNull()
      expect(
        restoreStageOpenState({ openIds: ['page.html'], activeTab: '', novncOpen: false }, ['page.html']),
      ).toEqual({
        openIds: ['page.html'],
        activeTab: REACT_STAGE_TAB_GRID,
        novncOpen: false,
      })
    })

    it('restores fixed sandbox tabs without treating them as artifacts', () => {
      const hasDesktop = selectedPlugins.has('desktop-browser')
      saveStageOpenState('ss-unit-run', {
        openIds: [],
        activeTab: 'browser',
        novncOpen: false,
        fixedOpen: ['browser', 'log', 'browser', 'nope'],
      })
      expect(sessionStorage.getItem('grasp.reactStageOpen:ss-unit-run')).toBeTruthy()
      expect(loadStageOpenState('ss-unit-run')).toEqual({
        openIds: [],
        activeTab: hasDesktop ? 'browser' : REACT_STAGE_TAB_GRID,
        novncOpen: false,
        fixedOpen: hasDesktop ? ['browser', 'log'] : ['log'],
      })
      expect(
        restoreStageOpenState(
          { openIds: ['gone.json'], activeTab: 'log', novncOpen: false, fixedOpen: ['log'] },
          ['page.html'],
        ),
      ).toEqual({
        openIds: [],
        activeTab: 'log',
        novncOpen: false,
        fixedOpen: ['log'],
      })
    })

    it.each(['browser', 'computer', 'log', REACT_STAGE_TAB_NOVNC, previewTabId(' report.html ')])(
      'restores %s consistently from memory and session storage', (activeTab) => {
        const hasDesktop = selectedPlugins.has('desktop-browser')
        const state = {
          openIds: [' report.html '],
          activeTab,
          novncOpen: true,
          fixedOpen: ['ide', 'browser', 'computer', 'log', 'computer', 'terminal', 'log'],
        }
        const expected = {
          ...state,
          activeTab: !hasDesktop && (activeTab === 'browser' || activeTab === 'computer') ? REACT_STAGE_TAB_GRID : activeTab,
          fixedOpen: hasDesktop ? ['ide', 'browser', 'computer', 'log', 'terminal'] : ['ide', 'log', 'terminal'],
        }
        const key = encodeURIComponent(activeTab)
        const memory = 'ss-unit-run-memory-' + key
        const storage = 'ss-unit-run-storage-' + key
        saveStageOpenState(memory, state)
        sessionStorage.removeItem('grasp.reactStageOpen:' + memory)
        sessionStorage.setItem('grasp.reactStageOpen:' + storage, JSON.stringify(state))
        for (const id of [memory, storage]) {
          const loaded = loadStageOpenState(id)
          expect(loaded).toEqual(expected)
          expect(restoreStageOpenState(loaded, state.openIds)).toEqual(expected)
        }
      },
    )
  })
})
