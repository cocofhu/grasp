// @vitest-environment happy-dom
import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import type { Artifact } from '@/lib/shared/types'
import {
  REACT_STAGE_TAB_GRID,
  REACT_STAGE_TAB_NOVNC,
  artifactFingerprint,
  artifactFriendlyNameKey,
  artifactTechnicalDisplayName,
  buildStageCardThumb,
  canAnnotateStageArtifact,
  expandStageArtifacts,
  extractVisualHtmlSummary,
  buildArtifactVersionChoices,
  filterStageGridArtifacts,
  isBookkeepingArtifact,
  isSamePreviewVisualCopy,
  isVisualPreviewArtifactName,
  loadStageOpenState,
  parseStructuredArtifactSummary,
  restoreStageOpenState,
  resetStageOpenStateForTests,
  saveStageOpenState,
  visualNodePageName,
  isHistoricalStageArtifact,
  shouldActivatePinnedPreview,
  artifactKindLabelKey,
  artifactRevision,
  closeStagePreviewTab,
  findArtifactByName,
  isOwnNodeArtifact,
  openStagePreviewTab,
  previewTabId,
  resolveEffectivePreviewPin,
  resolveStageRemoteKind,
  stageGridArtifactsWithPin,
  stageOpenStateStorageKey,
  wantsTextSummaryThumb,
  isIdleStageTab,
  shouldFocusPinnedOrAutoTab,
  markStageTabUnread,
  clearStageTabUnread,
} from './reactArtifactPreview'

function art(partial: Partial<Artifact> & Pick<Artifact, 'id' | 'name'>): Artifact {
  return {
    kind: 'html',
    nodeId: 'react',
    runId: 'r1',
    workflowName: 'wf',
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

  it('opens only explicit pins present in the session, including hidden files', () => {
    const page = art({ id: 'a', name: 'report.html', kind: 'html' })
    const internal = art({ id: 'b', name: 'visual_1.page.html', kind: 'html' })
    const artifacts = [page,internal]
    expect(resolveEffectivePreviewPin({ artifacts })).toBe('')
    expect(resolveEffectivePreviewPin({ artifacts, previewArtifact: 'absent.html' })).toBe('')
    expect(resolveEffectivePreviewPin({ artifacts, previewArtifact: ' report.html ' })).toBe('report.html')
    expect(filterStageGridArtifacts(artifacts)).toEqual([page])
    expect(stageGridArtifactsWithPin(artifacts, internal.name)).toEqual(artifacts)
    expect(stageGridArtifactsWithPin(artifacts, 'absent')).toEqual([page])
    expect(isBookkeepingArtifact(internal)).toBe(true)
  })

  it('maps kind to i18n keys', () => {
    expect(artifactKindLabelKey('html')).toContain('kindHtml')
    expect(artifactKindLabelKey('unknown')).toContain('kindFile')
  })

  it('treats foreign-node artifacts as read-only unless nodeId is empty', () => {
    expect(isOwnNodeArtifact({ nodeId: 'research' }, '')).toBe(true)
    expect(isOwnNodeArtifact({ nodeId: 'research' }, 'research')).toBe(true)
    expect(isOwnNodeArtifact({ nodeId: 'plan' }, 'research')).toBe(false)
    expect(isOwnNodeArtifact({ nodeId: '' }, 'research')).toBe(true)
    expect(canAnnotateStageArtifact(true, { nodeId: 'plan' }, 'research')).toBe(false)
    expect(canAnnotateStageArtifact(true, { nodeId: 'research' }, 'research')).toBe(true)
    expect(canAnnotateStageArtifact(false, { nodeId: 'research' }, 'research')).toBe(false)
    expect(canAnnotateStageArtifact(true, { id: 'historical-page:visual:1', nodeId: 'visual' }, 'visual')).toBe(false)
    expect(isHistoricalStageArtifact({ id: 'historical-page:visual:1' })).toBe(true)
  })

  it('hides the same-preview visual node page copy when page.html is present', () => {
    const page = art({ id: 'p', name: 'page.html', nodeId: 'visual_bqc5', content: '<p>same</p>' })
    const alias = art({ id: 'a', name: visualNodePageName('visual_bqc5'), nodeId: 'visual_bqc5', content: '<p>same</p>' })
    const other = art({ id: 'o', name: visualNodePageName('visual_other'), nodeId: 'visual_other', content: '<p>diff</p>' })
    const json = art({ id: 'j', name: 'node_complete.json', kind: 'json', nodeId: 'visual_bqc5' })
    const collapsed = expandStageArtifacts([page, alias, other, json])
    expect(collapsed.map((a) => a.name)).toEqual(['page.html', visualNodePageName('visual_other'), 'node_complete.json'])
    expect(isSamePreviewVisualCopy(alias, [page, alias])).toBe(true)
    expect(isSamePreviewVisualCopy(other, [page, alias, other])).toBe(false)
  })

  it('keeps a visual_*.page.html card when page.html is absent', () => {
    const alias = art({ id: 'a', name: visualNodePageName('visual_1'), nodeId: 'visual_1' })
    expect(expandStageArtifacts([alias]).map((a) => a.name)).toEqual([visualNodePageName('visual_1')])
  })

  it('builds version choices from archived snapshots plus the live revision', () => {
    const archived = [
      { artifactId: 'live', revision: 1, nodeId: 'visual_1', sizeBytes: 8, createdAt: 't1' },
      { artifactId: 'live', revision: 2, nodeId: 'visual_1', sizeBytes: 9, createdAt: 't2' },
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
    expect(buildArtifactVersionChoices(2, [{ artifactId: 'x', revision: 2, nodeId: 'n', sizeBytes: 1, createdAt: 't' }])).toEqual([
      { index: 2, revision: 2, latest: true, available: true },
    ])
    expect(buildArtifactVersionChoices(1, { items: [] } as unknown as [])).toEqual([
      { index: 1, revision: 1, latest: true, available: true },
    ])
  })

  it('resolves remoteKind with explicit override over sandbox default', () => {
    expect(resolveStageRemoteKind({ runId: 'r', nodeId: 'n' })).toBe('sandbox')
    expect(resolveStageRemoteKind({ runId: 'r', nodeId: 'n', inlineContent: true })).toBe('off')
    expect(resolveStageRemoteKind({ runId: 'r', nodeId: 'n', remoteKind: 'app' })).toBe('app')
    expect(resolveStageRemoteKind({ inlineContent: true, remoteKind: 'public' })).toBe('public')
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

  it('activates a pin when it changes or the named artifact first appears', () => {
    expect(shouldActivatePinnedPreview('page.html', ['note.md'])).toBe(false)
    expect(shouldActivatePinnedPreview('page.html', ['page.html'])).toBe(true)
    expect(shouldActivatePinnedPreview('page.html', ['page.html'], '', [])).toBe(true)
    expect(shouldActivatePinnedPreview('page.html', ['page.html'], 'page.html', ['note.md'])).toBe(true)
    expect(shouldActivatePinnedPreview('b.md', ['a.html', 'b.md'], 'a.html', ['a.html', 'b.md'])).toBe(true)
    expect(shouldActivatePinnedPreview('page.html', ['page.html', 'extra.md'], 'page.html', ['page.html'])).toBe(
      false,
    )
    expect(shouldActivatePinnedPreview('page.html', ['page.html'], '', [], true)).toBe(false)
    expect(shouldActivatePinnedPreview('page.html', ['page.html'], undefined, undefined, true)).toBe(false)
  })

  it('maps every reserved product to the shared friendly display-name keys', () => {
    expect(artifactFriendlyNameKey('research.json')).toBe('common.gateBodyLabels.research')
    expect(artifactFriendlyNameKey('root_cause.json')).toBe('common.gateBodyLabels.rootCause')
    expect(artifactFriendlyNameKey('clarified_requirement.json')).toBe(
      'common.gateBodyLabels.clarifiedRequirement',
    )
    expect(artifactFriendlyNameKey('plan.json')).toBe('common.gateBodyLabels.plan')
    expect(artifactFriendlyNameKey('test_result.json')).toBe('common.gateBodyLabels.testResult')
    expect(artifactFriendlyNameKey('review.json')).toBe('common.gateBodyLabels.review')
    expect(artifactFriendlyNameKey('implementation_result.json')).toBe(
      'common.gateBodyLabels.implementationResult',
    )
    expect(artifactFriendlyNameKey('page.html')).toBe('common.gateBodyLabels.pagePreview')
    expect(artifactFriendlyNameKey(visualNodePageName('visual_bqc5'))).toBe(
      'common.gateBodyLabels.pagePreview',
    )
    expect(artifactFriendlyNameKey('notes.json')).toBeNull()
    expect(artifactTechnicalDisplayName('page.html#iter-2')).toBe('page.html')
    expect(isVisualPreviewArtifactName('page.html')).toBe(true)
    expect(isVisualPreviewArtifactName('visual_1.page.html')).toBe(true)
    expect(isVisualPreviewArtifactName('research.json')).toBe(false)
  })

  it('parses structured JSON root title/summary and falls back when missing', () => {
    expect(
      parseStructuredArtifactSummary(
        JSON.stringify({ title: '调研标题', summary: '一段摘要', extra: 1 }),
      ),
    ).toEqual({ title: '调研标题', summary: '一段摘要' })
    expect(parseStructuredArtifactSummary(JSON.stringify({ title: '仅标题' }))).toEqual({
      title: '仅标题',
      summary: '',
    })
    expect(parseStructuredArtifactSummary(JSON.stringify({ summary: '仅摘要' }))).toEqual({
      title: '',
      summary: '仅摘要',
    })
    expect(parseStructuredArtifactSummary(JSON.stringify({ name: 'nope' }))).toBeNull()
    expect(parseStructuredArtifactSummary('not-json')).toBeNull()
    expect(parseStructuredArtifactSummary('')).toBeNull()
  })

  it('extracts visual HTML title/summary from title/h1 and meta/banner', () => {
    const html =
      '<!doctype html><html><head><title>Grasp · Demo</title>' +
      '<meta name="description" content="meta 摘要"/>' +
      '</head><body><div class="banner"><h1>主标题</h1><p>banner 段落</p></div></body></html>'
    expect(extractVisualHtmlSummary(html)).toEqual({
      title: 'Grasp · Demo',
      summary: 'meta 摘要',
    })
    const noMeta =
      '<html><body><div class="banner"><h1>工作流产物</h1><p>友好名 + 简单预览</p></div></body></html>'
    expect(extractVisualHtmlSummary(noMeta)).toEqual({
      title: '工作流产物',
      summary: '友好名 + 简单预览',
    })
    expect(extractVisualHtmlSummary('<html><body><div>x</div></body></html>')).toBeNull()
    expect(extractVisualHtmlSummary('<title>A &amp;lt; B &amp; C</title>')).toEqual({
      title: 'A &lt; B & C',
      summary: '',
    })
  })

  it('builds text thumbs for JSON/visual HTML and html thumbs for other HTML', () => {
    expect(wantsTextSummaryThumb({ kind: 'json', name: 'research.json' })).toBe(true)
    expect(wantsTextSummaryThumb({ kind: 'html', name: 'page.html' })).toBe(true)
    expect(wantsTextSummaryThumb({ kind: 'html', name: 'brand-row-preview.html' })).toBe(false)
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
    beforeEach(() => {
      resetStageOpenStateForTests('ss-unit-run')
    })
    afterEach(() => {
      resetStageOpenStateForTests('ss-unit-run')
    })

    it('persists and restores openNames + activeTab under runId+nodeId', () => {
      expect(stageOpenStateStorageKey('ss-unit-run', 'node-b')).toBe('appr.reactStageOpen:ss-unit-run:node-b')
      saveStageOpenState('ss-unit-run', 'node-b', {
        openNames: ['page.html', 'research.json'],
        activeTab: previewTabId('research.json'),
        novncOpen: false,
      })
      expect(loadStageOpenState('ss-unit-run', 'node-b')).toEqual({
        openNames: ['page.html', 'research.json'],
        activeTab: previewTabId('research.json'),
        novncOpen: false,
      })
      expect(loadStageOpenState('ss-unit-run', 'other')).toBeNull()
      expect(loadStageOpenState('', 'node-b')).toBeNull()
    })

    it('skips gone artifacts and recalculates the active tab', () => {
      const saved = {
        openNames: ['page.html', 'gone.json', 'research.json'],
        activeTab: previewTabId('gone.json'),
        novncOpen: false,
      }
      expect(restoreStageOpenState(saved, ['page.html', 'research.json'])).toEqual({
        openNames: ['page.html', 'research.json'],
        activeTab: previewTabId('research.json'),
        novncOpen: false,
      })
      expect(restoreStageOpenState(saved, [])).toEqual({
        openNames: ['page.html', 'gone.json', 'research.json'],
        activeTab: previewTabId('gone.json'),
        novncOpen: false,
      })
      expect(
        restoreStageOpenState(
          { openNames: [], activeTab: REACT_STAGE_TAB_GRID, novncOpen: false },
          ['page.html'],
        ),
      ).toBeNull()
    })

    it('treats an empty saved tab as the artifact grid', () => {
      expect(
        restoreStageOpenState({ openNames: [], activeTab: '', novncOpen: false }, ['page.html']),
      ).toBeNull()
      expect(
        restoreStageOpenState({ openNames: ['page.html'], activeTab: '', novncOpen: false }, ['page.html']),
      ).toEqual({
        openNames: ['page.html'],
        activeTab: REACT_STAGE_TAB_GRID,
        novncOpen: false,
      })
    })

    it('restores fixed sandbox tabs without treating them as artifacts', () => {
      saveStageOpenState('ss-unit-run', 'node-b', {
        openNames: [],
        activeTab: 'browser',
        novncOpen: false,
        fixedOpen: ['browser', 'log', 'browser', 'nope'],
      })
      expect(loadStageOpenState('ss-unit-run', 'node-b')).toEqual({
        openNames: [],
        activeTab: 'browser',
        novncOpen: false,
        fixedOpen: ['browser', 'log'],
      })
      expect(
        restoreStageOpenState(
          { openNames: ['gone.json'], activeTab: 'log', novncOpen: false, fixedOpen: ['log'] },
          ['page.html'],
        ),
      ).toEqual({
        openNames: [],
        activeTab: 'log',
        novncOpen: false,
        fixedOpen: ['log'],
      })
    })
  })
})
