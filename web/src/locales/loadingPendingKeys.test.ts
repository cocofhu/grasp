/**
 * Demo-locked Loading/Pending locale parity (专项三).
 * Must not rely only on locales.compile.test — assert zh/en key symmetry and exact copy.
 */
import { describe, expect, it } from 'vitest'
import zhCommon from '@/locales/zh-CN/common.json'
import enCommon from '@/locales/en/common.json'
import zhPages from '@/locales/zh-CN/pages.json'
import enPages from '@/locales/en/pages.json'

function leafKeys(node: unknown, prefix = ''): string[] {
  if (typeof node === 'string') return [prefix]
  if (!node || typeof node !== 'object' || Array.isArray(node)) return []
  return Object.entries(node as Record<string, unknown>).flatMap(([k, v]) =>
    leafKeys(v, prefix ? `${prefix}.${k}` : k),
  )
}

function atPath(root: unknown, path: string): unknown {
  return path.split('.').reduce<unknown>((acc, k) => (acc as Record<string, unknown> | undefined)?.[k], root)
}

describe('loading/pending Demo-locked locale keys', () => {
  const demoCommon: Array<[string, string, string]> = [
    ['buttons.saving', '保存中…', 'Saving…'],
    ['buttons.deleting', '删除中…', 'Deleting…'],
    ['buttons.refreshing', '正在刷新…', 'Refreshing…'],
    ['buttons.copying', '复制中…', 'Copying…'],
    ['buttons.creating', '创建中…', 'Creating…'],
    ['buttons.starting', '启动中…', 'Starting…'],
    ['loading.inProgress', '加载中', 'Loading'],
    ['loading.refreshing', '正在刷新', 'Refreshing'],
    ['loading.retry', '重试', 'Retry'],
    ['loading.timeout', '请求超时', 'Request timed out'],
    ['loading.failed', '加载失败', 'Failed to load'],
    ['loading.label', '加载中', 'Loading'],
    ['loading.stuck', '可能卡死 · 请求仍在进行，可继续等待或重试', 'May be stuck · request still running; wait or retry'],
  ]

  it('zh/en common.buttons + common.loading key trees are symmetric', () => {
    const zhBtn = leafKeys((zhCommon as { common: { buttons: unknown } }).common.buttons)
    const enBtn = leafKeys((enCommon as { common: { buttons: unknown } }).common.buttons)
    expect(zhBtn.sort()).toEqual(enBtn.sort())
    const zhLoad = leafKeys((zhCommon as { common: { loading: unknown } }).common.loading)
    const enLoad = leafKeys((enCommon as { common: { loading: unknown } }).common.loading)
    expect(zhLoad.sort()).toEqual(enLoad.sort())
    expect(zhLoad.sort()).toEqual([
      'failed',
      'inProgress',
      'label',
      'refreshing',
      'retry',
      'stuck',
      'timeout',
    ])
    expect(atPath(zhCommon.common, 'loading.elapsed')).toBeUndefined()
    expect(atPath(enCommon.common, 'loading.elapsed')).toBeUndefined()
  })

  it('locks Demo pending / stuck copy in zh and en', () => {
    for (const [path, zh, en] of demoCommon) {
      expect(atPath(zhCommon.common, path), `zh common.${path}`).toBe(zh)
      expect(atPath(enCommon.common, path), `en common.${path}`).toBe(en)
    }
  })

  it('keeps the preview submission copy without unused generic progress labels', () => {
    for (const path of ['buttons.sending', 'buttons.submitting', 'status.cancelling']) {
      expect(atPath(zhCommon.common, path)).toBeUndefined()
      expect(atPath(enCommon.common, path)).toBeUndefined()
    }
    expect(zhPages.pages.appPreview.feedback.sending).toBe('提交中…')
    expect(enPages.pages.appPreview.feedback.sending).toBe('Submitting…')
  })

})
