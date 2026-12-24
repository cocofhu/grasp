// @vitest-environment node
/**
 * Radius zero-clearance gate (plan g4): no rounded-none leftovers in product
 * sources, plus hard contracts for home / switch / demo / analytics / login.
 */
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { sourceRoots } from '@/test/sourceRoots'
import { describe, expect, it } from 'vitest'

const here = dirname(fileURLToPath(import.meta.url))
const srcRoot = join(here, '..')

const SCAN_EXTS = new Set(['.vue', '.ts', '.css'])

function walk(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    if (name === 'node_modules' || name === 'dist') continue
    const full = join(dir, name)
    const st = statSync(full)
    if (st.isDirectory()) {
      walk(full, out)
      continue
    }
    const lower = name.toLowerCase()
    // Skip *.test.ts / *.spec.ts; keep product .ts/.vue/.css
    if (/\.(test|spec)\.ts$/.test(lower)) continue
    const dot = lower.lastIndexOf('.')
    const ext = dot >= 0 ? lower.slice(dot) : ''
    if (!SCAN_EXTS.has(ext)) continue
    out.push(full)
  }
  return out
}

function read(relFromSrc: string): string {
  return readFileSync(join(srcRoot, relFromSrc), 'utf8')
}

describe('radius zero clearance', () => {
  it('has no rounded-none in shipped .vue / non-test .ts / .css', () => {
    const hits: string[] = []
    for (const file of sourceRoots.flatMap((root) => walk(root))) {
      const text = readFileSync(file, 'utf8')
      if (!text.includes('rounded-none')) continue
      // Line-level report for actionable failures
      text.split(/\r?\n/).forEach((line, i) => {
        if (line.includes('rounded-none')) {
          hits.push(`${relative(srcRoot, file)}:${i + 1}:${line.trim().slice(0, 160)}`)
        }
      })
    }
    expect(hits).toEqual([])
  })

  it('AppSwitch uses capsule rounded-full (not rounded-none)', () => {
    const src = read('components/ui/AppSwitch.vue')
    expect(src).toMatch(/role="switch"[^>]*class="[^"]*\brounded-full\b/)
    expect(src).not.toMatch(/rounded-none/)
  })

  it('ClarifyDemoFrame root uses card radius rounded-lg', () => {
    const src = read('../../plugins/conversation/web/components/conversation/ClarifyDemoFrame.vue')
    expect(src).toMatch(/class="[^"]*\brounded-lg\b[^"]*border/)
  })

  it('TokenAnalyticsView filter selects and clear use the shared controls', () => {
    const src = read('../../plugins/conversation/web/views/TokenAnalyticsView.vue')
    // AppSelect / AppButton own the control radius (rounded-md) for every filter.
    for (const id of ['model', 'status', 'phase']) {
      expect(src).toMatch(new RegExp(`<AppSelect[^>]*data-testid="token-analytics-filter-${id}"`))
    }
    expect(src).not.toMatch(/<select\b/)
    expect(src).toMatch(/<AppButton[^>]*data-testid="token-analytics-clear"[^>]*@click="clearFilters"/)
  })

  it('LoginView login card uses shell radius rounded-xl', () => {
    const src = read('../../plugins/identity/web/views/LoginView.vue')
    expect(src).toMatch(/class="[^"]*\brounded-xl\b[^"]*border border-line bg-surface/)
  })

  it('AppShell mobile-nav-drawer is app-sidebar-card with inset (not flush inset-y-0)', () => {
    const src = read('components/shell/AppShell.vue')
    const aside = src.match(/<aside[\s\S]*?data-testid="mobile-nav-drawer"[\s\S]*?>/)?.[0]
    expect(aside).toBeTruthy()
    expect(aside!).toMatch(/\bapp-sidebar-card\b/)
    expect(aside!).not.toMatch(/\binset-y-0\b/)
    expect(aside!).toMatch(/\bleft-3\.5\b/)
    const close = src.match(/<button[\s\S]*?data-testid="mobile-nav-close"[\s\S]*?>/)?.[0]
    expect(close).toBeTruthy()
    expect(close!).toMatch(/\brounded-md\b/)
  })

  it('StatusMetrics compact strip uses control 8px rounded-md', () => {
    const src = read('../../plugins/conversation/web/components/shell/StatusMetrics.vue')
    // g1.1: compact is a container (not a single button); bar surface keeps 8px
    const compact = src.match(/<(?:div|button)[\s\S]*?data-testid="status-metrics-compact"[\s\S]*?>/)?.[0]
    expect(compact).toBeTruthy()
    expect(compact!).toMatch(/\brounded-md\b/)
  })

  it('AppDrawer sheet follows shell 16px via app-sidebar-card', () => {
    const src = read('components/ui/AppDrawer.vue')
    expect(src).toMatch(/\bapp-sidebar-card\b/)
  })

  it('InstallationAuditPanel boxed search and export controls use role radii', () => {
    const src = read('../../plugins/identity/web/components/audit/InstallationAuditPanel.vue')
    expect(src).toMatch(/\.btn\s*\{[^}]*border-radius:\s*8px/s)
    expect(src).toMatch(/\.search\s*\{[^}]*border-radius:\s*8px/s)
  })

  it('LangSelect ghost trigger uses control rounded-md (plan g3.2)', () => {
    const src = read('components/ui/LangSelect.vue')
    expect(src).toMatch(/variant === 'ghost'[\s\S]*?\brounded-md\b/)
  })

})
