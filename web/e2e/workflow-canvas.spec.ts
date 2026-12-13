/**
 * Canvas acceptance on the production WorkflowEditorView / WorkflowCanvas:
 * palette drag, outlet quick-add, edge insert, undo/redo, edge note edit,
 * autosave survives reload, run statuses; plus light/dark screenshots.
 */
import { expect, test, type Page } from '@playwright/test'
import { mkdirSync, readFileSync } from 'node:fs'
import { CANVAS_AGENTS } from './workflow-canvas-fixtures'

const SHOT = '/tmp/workflow-canvas-shots'
mkdirSync(SHOT, { recursive: true })

type Graph = { nodes: Record<string, unknown>[]; edges: Record<string, unknown>[] }
type Store = { wf: Record<string, unknown> & Graph; saves: number }

function freshStore(graph: Graph = { nodes: [], edges: [] }): Store {
  return {
    saves: 0,
    wf: {
      id: 'wf-canvas',
      name: '画布验收',
      description: '',
      status: 'draft',
      version: 1,
      updatedAt: '2026-10-05T00:00:00Z',
      ...graph,
    },
  }
}

async function mockApis(page: Page, store: Store) {
  await page.route('**/api/**', async (route) => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (!path.startsWith('/api/')) return route.continue()
    const method = req.method()
    if (path === '/api/workflows/wf-canvas' && method === 'GET') return route.fulfill({ json: store.wf })
    if (path === '/api/workflows/wf-canvas' && method === 'PUT') {
      const body = req.postDataJSON() as Store['wf']
      store.saves++
      store.wf = { ...store.wf, ...body, version: (store.wf.version as number) + 1 }
      return route.fulfill({ json: store.wf })
    }
    if (path === '/api/agents') return route.fulfill({ json: CANVAS_AGENTS.map((a) => ({ ...a, files: [], mcp: [], env: {} })) })
    if (path.startsWith('/api/workflows')) return route.fulfill({ json: [] })
    if (path === '/api/projects') return route.fulfill({ json: [{ id: 'p-web', name: 'web', repoUrl: 'https://github.com/example/web.git', defaultBranch: 'main' }] })
    return route.fulfill({ json: {} })
  })
}

async function openEditor(page: Page, store: Store, theme: 'light' | 'dark' = 'light') {
  await mockApis(page, store)
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(`/workflow-canvas.html?theme=${theme}`)
  await expect(page.getByTestId('workflow-canvas')).toBeVisible({ timeout: 15_000 })
}


const nodes = (page: Page) => page.locator('.vue-flow__node')
const edges = (page: Page) => page.locator('.vue-flow__edge')

async function startFromTemplate(page: Page) {
  await page.getByTestId('empty-canvas-template').click()
  await expect(nodes(page)).toHaveCount(5)
  await expect(edges(page)).toHaveCount(5)
}

/** Hover the true midpoint of an edge path (bounding-box centres can sit on other edges). */
async function hoverEdge(page: Page, id: string) {
  const pt = await page.getByTestId(`canvas-edge-${id}`).evaluate((el) => {
    const path = el as SVGPathElement
    const p = path.getPointAtLength(path.getTotalLength() / 2)
    const m = path.getScreenCTM()!
    return { x: p.x * m.a + p.y * m.c + m.e, y: p.x * m.b + p.y * m.d + m.f }
  })
  await page.mouse.move(pt.x, pt.y)
}

async function paneBox(page: Page) {
  const box = await page.locator('.vue-flow__pane').boundingBox()
  if (!box) throw new Error('pane not visible')
  return box
}

test('the saved canvas template routes failed review back to implementation', async ({ page }) => {
  const store = freshStore()
  await openEditor(page, store)
  await startFromTemplate(page)
  await page.getByTestId('editor-save').click()
  await expect.poll(() => store.saves).toBe(1)
  // The engine runs this exact topology with the built-in Agent capabilities.
  const saved = { nodes: store.wf.nodes.map(({ id, type }) => ({ id, type })), edges: store.wf.edges }
  const fixture = new URL('../../server/internal/engine/testdata/canvas_default.json', import.meta.url)
  expect(saved).toEqual(JSON.parse(readFileSync(fixture, 'utf8')))
})

test('legacy graphs open for repair without offering removed elements', async ({ page }) => {
  const store = freshStore({
    nodes: [
      { id: 'in', type: 'input', label: '输入', position: { x: 0, y: 0 }, config: {} },
      { id: 'old', type: 'human_gate', label: '旧节点', position: { x: 300, y: 0 }, config: {} },
      { id: 'end', type: 'output', label: '输出', position: { x: 600, y: 0 }, config: {} },
    ],
    edges: [
      { id: 'old-edge', source: 'in', target: 'old', kind: 'failure', when: 'x' },
      { id: 'tail', source: 'old', target: 'end' },
    ],
  })
  await openEditor(page, store)
  await expect(page.getByTestId('workflow-needs-repair')).toContainText('修改画布')
  for (const type of ['set_var', 'branch', 'human_gate']) {
    await expect(page.getByTestId('palette-item-type:' + type)).toHaveCount(0)
  }
  await page.getByTestId('canvas-node-old').click()
  await page.getByTestId('inspector-delete').click()
  await expect(page.getByTestId('workflow-needs-repair')).toHaveCount(0)
  await page.getByTestId('editor-save').click()
  await expect.poll(() => store.saves).toBe(1)
  expect(store.wf.nodes.map((node) => node.type)).toEqual(['input', 'output'])
})

test('palette drag adds a node at the drop point', async ({ page }) => {
  await openEditor(page, freshStore())
  await page.getByTestId('empty-canvas-blank').click()
  await expect(nodes(page)).toHaveCount(2)
  const pane = await paneBox(page)
  await page.getByTestId('palette-item-agent:实现').dragTo(page.locator('.vue-flow__pane'), {
    targetPosition: { x: pane.width / 2, y: pane.height - 120 },
  })
  await expect(nodes(page)).toHaveCount(3)
  await expect(page.locator('.vue-flow__node').filter({ hasText: '实现' })).toBeVisible()
})

test('dragging an outlet to empty space opens quick add and connects the new node', async ({ page }) => {
  await openEditor(page, freshStore())
  await page.getByTestId('empty-canvas-blank').click()
  const before = await edges(page).count()
  const outlet = page.locator('.vue-flow__node-control').getByTestId('canvas-outlet-default').first()
  const ob = await outlet.boundingBox()
  if (!ob) throw new Error('outlet not visible')
  await page.mouse.move(ob.x + ob.width / 2, ob.y + ob.height / 2)
  await page.mouse.down()
  await page.mouse.move(ob.x + 120, ob.y + 220, { steps: 8 })
  await page.mouse.move(ob.x + 160, ob.y + 240, { steps: 4 })
  await page.mouse.up()
  await expect(page.getByTestId('quick-add')).toBeVisible()
  await page.getByTestId('quick-add-item-agent:交付').click()
  await expect(nodes(page)).toHaveCount(3)
  await expect(edges(page)).toHaveCount(before + 1)
})

test('insert at edge midpoint, undo and redo', async ({ page }) => {
  await openEditor(page, freshStore())
  await startFromTemplate(page)
  await hoverEdge(page, 'e_input_clarify')
  await page.getByTestId('canvas-edge-insert').click()
  await expect(page.getByTestId('quick-add')).toBeVisible()
  await page.getByTestId('quick-add-item-agent:交付').click()
  await expect(nodes(page)).toHaveCount(6)
  await expect(edges(page)).toHaveCount(6)
  await expect(page.locator('.vue-flow__node').filter({ hasText: '交付' })).toHaveCount(1)

  await page.getByTestId('canvas-undo').click()
  await expect(nodes(page)).toHaveCount(5)
  await expect(page.locator('.vue-flow__node').filter({ hasText: '交付' })).toHaveCount(0)
  await page.getByTestId('canvas-redo').click()
  await expect(nodes(page)).toHaveCount(6)
  await page.keyboard.press('Control+z')
  await expect(nodes(page)).toHaveCount(5)
  await page.keyboard.press('Control+Shift+z')
  await expect(nodes(page)).toHaveCount(6)
})

test('connecting an occupied outlet replaces its edge, previews it while dragging, and Undo restores it', async ({ page }) => {
  await openEditor(page, freshStore())
  await startFromTemplate(page)
  const outlet = page.getByTestId('canvas-node-input').getByTestId('canvas-outlet-default')
  const port = page.getByTestId('canvas-node-implement').getByTestId('canvas-port-in')
  const ob = (await outlet.boundingBox())!
  const pb = (await port.boundingBox())!

  await page.mouse.move(ob.x + ob.width / 2, ob.y + ob.height / 2)
  await page.mouse.down()
  await page.mouse.move((ob.x + pb.x) / 2, (ob.y + pb.y) / 2 + 40, { steps: 6 })
  await expect(page.getByTestId('canvas-edge-e_input_clarify')).toHaveAttribute('data-replacing', 'true')
  await page.mouse.move(pb.x + pb.width / 2, pb.y + pb.height / 2, { steps: 6 })
  await page.mouse.up()

  await expect(page.getByTestId('canvas-edge-e_input_clarify')).toHaveCount(0)
  await expect(edges(page)).toHaveCount(5)
  await expect(page.locator('[data-testid^="canvas-edge-"][data-replacing]')).toHaveCount(0)
  const toastHost = page.getByTestId('toast-host')
  await expect(toastHost).toContainText('已替换')
  await expect(toastHost).not.toContainText('无条件连线')
  await page.screenshot({ path: `${SHOT}/edge-replaced.png` })

  await toastHost.getByTestId('toast-action').click()
  await expect(page.getByTestId('canvas-edge-e_input_clarify')).toHaveCount(1)
  await expect(edges(page)).toHaveCount(5)
})

test('inspector capabilities chips do not overlap or overflow in English', async ({ page }) => {
  await mockApis(page, freshStore())
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/workflow-canvas.html?lang=en')
  await expect(page.getByTestId('workflow-canvas')).toBeVisible({ timeout: 15_000 })
  await startFromTemplate(page)
  await page.getByTestId('canvas-node-clarify').click()
  const caps = page.getByTestId('inspector-caps-list')
  await expect(caps).toBeVisible()
  await expect(caps).not.toContainText(/[\u3400-\u9fff]/)
  await page.getByTestId('inspector-capabilities').screenshot({ path: `${SHOT}/inspector-caps-en.png` })

  const problems = await caps.evaluate((root) => {
    const out: string[] = []
    const chips = [...root.querySelectorAll<HTMLElement>('.insp-chip')]
    const rects = chips.map((c) => c.getBoundingClientRect())
    chips.forEach((c, i) => {
      if (c.scrollWidth > c.clientWidth + 1 || c.scrollHeight > c.clientHeight + 1) out.push(`clipped: ${c.textContent}`)
      const parent = c.parentElement!.getBoundingClientRect()
      if (rects[i]!.right > parent.right + 0.5) out.push(`overflows row: ${c.textContent}`)
      for (let j = i + 1; j < chips.length; j++) {
        const a = rects[i]!
        const b = rects[j]!
        if (a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5) {
          out.push(`overlap: ${c.textContent} / ${chips[j]!.textContent}`)
        }
      }
    })
    for (const dt of root.querySelectorAll<HTMLElement>('dt')) {
      if (dt.scrollWidth > dt.clientWidth + 1 || dt.getClientRects().length !== 1 || dt.getBoundingClientRect().height > 26) out.push(`label wraps: ${dt.textContent}`)
    }
    return { out, chips: chips.length }
  })
  expect(problems.chips).toBeGreaterThan(5)
  expect(problems.out).toEqual([])
})

test('edge note edit saves manually and survives reload; node drag snaps to the grid', async ({ page }) => {
  const store = freshStore()
  await openEditor(page, store)
  await startFromTemplate(page)

  await hoverEdge(page, 'e_clarify_implement')
  await page.getByTestId('canvas-edge-edit').click()
  await expect(page.getByTestId('edge-when-input')).toHaveCount(0)
  await expect(page.getByTestId('edge-kind-select').locator('option')).toHaveCount(2)
  await page.getByTestId('edge-note-input').fill('需求已确认')
  await page.getByTestId('edge-done').click()
  await expect(page.getByTestId('edge-label-editor')).toHaveCount(0)

  const node = page.getByTestId('canvas-node-implement')
  const nb = await node.boundingBox()
  if (!nb) throw new Error('node not visible')
  await page.mouse.move(nb.x + 40, nb.y + 14)
  await page.mouse.down()
  await page.mouse.move(nb.x + 40 + 37, nb.y + 14 + 61, { steps: 10 })
  await expect(page.getByTestId('canvas-guides')).toBeAttached()
  await page.mouse.up()

  await expect(page.getByTestId('editor-save-status')).toContainText('未保存')
  await page.getByTestId('editor-save').click()
  await expect(page.getByTestId('editor-save-status')).toContainText('已保存', { timeout: 10_000 })
  await expect
    .poll(() => (store.wf.edges as { id: string; label?: string }[]).find((e) => e.id === 'e_clarify_implement')?.label)
    .toBe('需求已确认')
  const saved = (store.wf.nodes as { id: string; position: { x: number; y: number } }[]).find((n) => n.id === 'implement')!
  expect(saved.position.x % 8).toBe(0)
  expect(saved.position.y % 8).toBe(0)

  await page.reload()
  await expect(page.getByTestId('workflow-canvas')).toBeVisible({ timeout: 15_000 })
  await expect(nodes(page)).toHaveCount(5)
  await expect(page.getByTestId('empty-canvas')).toHaveCount(0)
  const label = page.getByTestId('canvas-edge-mid-e_clarify_implement').getByTestId('canvas-edge-label')
  await expect(label).toHaveText('需求已确认')
  await label.click()
  await expect(page.getByTestId('edge-note-input')).toHaveValue('需求已确认')
})

for (const [width, theme] of [[1440, 'light'], [1024, 'dark']] as const) {
  test(`workflow settings use consistent controls and searchable choices at ${width}px ${theme}`, async ({ page }) => {
    const store = freshStore()
    await openEditor(page, store, theme)
    await startFromTemplate(page)
    await page.getByTestId('editor-defaults').click()
    await page.setViewportSize({ width, height: 900 })
    const dialog = page.getByRole('dialog')
    await expect(dialog).toBeVisible()
    await expect(dialog.locator('select, input[type="checkbox"]')).toHaveCount(0)
    await dialog.screenshot({ animations: 'disabled', path: `${SHOT}/workflow-settings-${width}-${theme}.png` })

    await dialog.getByTestId('workflow-repos-settings').getByRole('switch', { name: 'web', exact: true }).click()
    await dialog.getByTestId('repo-choice-branch-p-web').fill('release')
    await dialog.getByTestId('repo-choice-branch-p-web').blur()
    await dialog.getByRole('button', { name: '添加变量', exact: true }).click()
    await dialog.getByTestId('workflow-variables-settings').getByRole('textbox', { name: '变量名', exact: true }).fill('COUNT')
    await dialog.getByRole('button', { name: '变量类型', exact: true }).click()
    await page.getByRole('combobox', { name: '搜索…', exact: true }).fill('数字')
    await page.getByRole('option', { name: '数字', exact: true }).click()
    await dialog.getByRole('spinbutton', { name: '默认值', exact: true }).fill('12')

    await expect(page.getByTestId('workflow-gate-settings')).toHaveCount(0)
    await expect(dialog.locator('select, input[type="checkbox"]')).toHaveCount(0)
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
    await dialog.screenshot({ animations: 'disabled', path: `${SHOT}/workflow-settings-expanded-${width}-${theme}.png` })
    await dialog.getByRole('button', { name: '保存', exact: true }).click()
    await expect.poll(() => store.wf.defaults).toMatchObject({
      repos: [{ projectId: 'p-web', branch: 'release' }],
      variables: [{ name: 'COUNT', type: 'number', value: 12 }],
    })
    expect(store.wf.defaults).not.toHaveProperty('gateAuto')
  })
}

test('run canvas shows running and failed node states', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/workflow-canvas.html?view=run&scenario=running')
  await expect(page.getByTestId('canvas-node-implement')).toHaveAttribute('data-status', 'running')
  await expect(page.getByTestId('canvas-node-clarify')).toHaveAttribute('data-status', 'completed')
  await expect(page.getByTestId('canvas-node-implement').getByTestId('canvas-node-iteration')).toBeVisible()
  await expect(page.getByTestId('canvas-palette')).toHaveCount(0)

  await page.goto('/workflow-canvas.html?view=run&scenario=failed')
  await expect(page.getByTestId('canvas-node-test_review')).toHaveAttribute('data-status', 'failed')
  await expect(page.getByTestId('canvas-node-fail')).toContainText('登录接口返回 500')
})

test('run canvas draws every edge when the graph arrives after mount', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/workflow-canvas.html?view=run&scenario=running&async=1')
  await expect(page.locator('.vue-flow__node')).toHaveCount(5)
  await expect(page.locator('path.cedge-path')).toHaveCount(5)
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${SHOT}/run-async.png` })
})

test('editor: middle-button drag pans, dragging blank space box-selects', async ({ page }) => {
  await openEditor(page, freshStore())
  await startFromTemplate(page)
  const transform = () => page.locator('.vue-flow__transformationpane').getAttribute('style')
  const pane = await paneBox(page)
  const before = await transform()
  await page.mouse.move(pane.x + 40, pane.y + pane.height - 60)
  await page.mouse.down({ button: 'middle' })
  await page.mouse.move(pane.x + 140, pane.y + pane.height - 120, { steps: 6 })
  await page.mouse.up({ button: 'middle' })
  await expect.poll(transform).not.toBe(before)
  await expect(page.locator('.vue-flow__node.selected')).toHaveCount(0)

  const first = (await nodes(page).first().boundingBox())!
  await page.mouse.move(first.x - 30, first.y - 30)
  await page.mouse.down()
  await page.mouse.move(first.x + first.width + 20, first.y + first.height + 20, { steps: 6 })
  await page.mouse.up()
  await expect(page.locator('.vue-flow__node.selected')).not.toHaveCount(0)
  await expect(page.getByTestId('canvas-selection-bar')).toBeVisible()
})

test('mouse wheel zooms the canvas', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/workflow-canvas.html?view=run&scenario=running')
  await expect(page.locator('.vue-flow__node')).toHaveCount(5)
  await page.waitForTimeout(400)
  const zoom = page.getByTestId('canvas-zoom')
  const before = await zoom.textContent()
  await page.mouse.move(400, 300)
  await page.mouse.wheel(0, -400)
  await expect(zoom).not.toHaveText(before || '')
})

for (const theme of ['light', 'dark'] as const) {
  test(`screenshots (${theme}): empty, default, running, failed`, async ({ page }) => {
    await openEditor(page, freshStore(), theme)
    await expect(page.getByTestId('empty-canvas')).toBeVisible()
    await page.screenshot({ path: `${SHOT}/${theme}-empty.png` })
    await startFromTemplate(page)
    await page.mouse.move(0, 0)
    await page.waitForTimeout(400)
    await page.screenshot({ path: `${SHOT}/${theme}-default.png` })
    for (const scenario of ['running', 'failed'] as const) {
      await page.goto(`/workflow-canvas.html?view=run&scenario=${scenario}&theme=${theme}`)
      await expect(page.locator('.vue-flow__node')).toHaveCount(5)
      await page.waitForTimeout(600)
      await page.screenshot({ path: `${SHOT}/${theme}-${scenario}.png` })
    }
  })
}

test('clicking 交付 stays responsive through pointer moves, cancel and drop', async ({ page }) => {
  await openEditor(page, freshStore())
  await startFromTemplate(page)
  await expect(page.getByTestId('palette-item-agent:交付')).toBeVisible()

  await page.getByTestId('palette-item-agent:交付').click()
  await expect(page.getByTestId('palette-item-agent:交付')).toHaveAttribute('data-placing', 'true')
  const hint = page.getByTestId('canvas-place-hint')
  await expect(hint).toContainText('点击画布放置')
  await expect(hint).toContainText('交付')
  await expect(nodes(page)).toHaveCount(5)

  const pane = await paneBox(page)
  await page.evaluate(() => {
    const w = window as unknown as { __frames: number[]; __stop: boolean; __long: number[] }
    w.__frames = []
    w.__long = []
    w.__stop = false
    try {
      const obs = new PerformanceObserver((list) => {
        for (const e of list.getEntries()) if (e.duration >= 50) w.__long.push(e.duration)
      })
      obs.observe({ type: 'longtask' })
    } catch {
      /* longtask is optional; frame gaps below are the responsiveness signal */
    }
    const tick = (ts: number) => {
      w.__frames.push(ts)
      if (!w.__stop) requestAnimationFrame(tick)
    }
    requestAnimationFrame(tick)
  })

  const x0 = pane.x + pane.width * 0.72
  const y0 = pane.y + pane.height * 0.78
  for (let s = 0; s < 40; s++) await page.mouse.move(x0 + (s % 8) * 14, y0 + Math.floor(s / 8) * 12)

  const ghost = page.getByTestId('canvas-place-ghost')
  await expect(ghost).toBeVisible()
  await expect(ghost).toContainText('交付')
  const spot = await ghost.evaluate((el) => {
    const host = el.offsetParent?.getBoundingClientRect() ?? el.parentElement!.getBoundingClientRect()
    const r = el.getBoundingClientRect()
    return { visibility: getComputedStyle(el).visibility, left: r.left, top: r.top, hostLeft: host.left, hostTop: host.top }
  })
  expect(spot.visibility).toBe('visible')
  expect(spot.left).toBeGreaterThan(spot.hostLeft + 24)
  expect(spot.top).toBeGreaterThan(spot.hostTop + 24)

  const timing = await page.evaluate(() => {
    const w = window as unknown as { __frames: number[]; __stop: boolean; __long: number[] }
    w.__stop = true
    const f = w.__frames
    const gaps = f.slice(1).map((t, i) => t - f[i]!)
    return {
      frames: f.length,
      maxGap: gaps.length ? Math.max(...gaps) : Number.POSITIVE_INFINITY,
      longest: w.__long.length ? Math.max(...w.__long) : 0,
    }
  })
  expect(timing.frames).toBeGreaterThan(8)
  expect(timing.maxGap).toBeLessThan(400)
  expect(timing.longest).toBeLessThan(250)

  await page.getByTestId('canvas-place-cancel').click()
  await expect(hint).toHaveCount(0)
  await expect(nodes(page)).toHaveCount(5)

  const paneEl = page.locator('.vue-flow__pane')
  await page.getByTestId('palette-item-agent:交付').click()
  await page.mouse.move(x0, y0)
  await expect(ghost).toBeVisible()
  await paneEl.click({ position: { x: pane.width * 0.72, y: pane.height * 0.78 } })
  await expect(nodes(page)).toHaveCount(6)
  await expect(page.locator('.vue-flow__node').filter({ hasText: '交付' })).toBeVisible()
  await expect(hint).toHaveCount(0)

  await page.getByTestId('palette-item-agent:交付').click()
  await paneEl.click({ position: { x: pane.width * 0.62, y: pane.height * 0.55 }, modifiers: ['Shift'] })
  await expect(nodes(page)).toHaveCount(7)
  await expect(hint).toContainText('交付')

  await page.keyboard.press('Escape')
  await expect(hint).toHaveCount(0)
  await expect(nodes(page)).toHaveCount(7)

  await page.getByTestId('palette-item-agent:交付').click()
  await expect(hint).toBeVisible()
  await page.getByTestId('palette-item-agent:交付').click()
  await expect(hint).toHaveCount(0)

  for (const id of ['palette-item-agent:实现', 'palette-item-type:output']) {
    const before = await nodes(page).count()
    await page.getByTestId(id).click()
    await expect(hint).toBeVisible()
    await page.mouse.move(pane.x + pane.width * 0.4, pane.y + pane.height * 0.42, { steps: 8 })
    await expect(ghost).toBeVisible()
    await page.getByTestId('canvas-place-cancel').click()
    await expect(hint).toHaveCount(0)
    await expect(nodes(page)).toHaveCount(before)
    await page.getByTestId(id).click()
    await paneEl.click({ position: { x: pane.width * 0.4, y: pane.height * 0.42 } })
    await expect(nodes(page)).toHaveCount(before + 1)
    await expect(hint).toHaveCount(0)
  }
})

test('200-node graph stays responsive while dragging', async ({ page }) => {
  const big: Graph = { nodes: [], edges: [] }
  for (let i = 0; i < 200; i++) {
    big.nodes.push({
      id: `n${i}`,
      type: i === 0 ? 'input' : i === 199 ? 'output' : 'agent',
      label: `节点 ${i}`,
      position: { x: (i % 20) * 280, y: Math.floor(i / 20) * 120 },
      config: i === 0 ? { variables: [] } : { agent_profile: '实现', prompt: '任务' },
    })
    if (i > 0) big.edges.push({ id: `e${i}`, source: `n${i - 1}`, target: `n${i}` })
  }
  await openEditor(page, freshStore(big))
  await expect(nodes(page).first()).toBeVisible()
  const nb = await page.getByTestId('canvas-node-n0').boundingBox()
  if (!nb) throw new Error('node not visible')
  await page.evaluate(() => {
    const w = window as unknown as { __frames: number[]; __stop: boolean }
    w.__frames = []
    w.__stop = false
    const tick = (ts: number) => {
      w.__frames.push(ts)
      if (!w.__stop) requestAnimationFrame(tick)
    }
    requestAnimationFrame(tick)
  })
  await page.mouse.move(nb.x + 30, nb.y + 14)
  await page.mouse.down()
  for (let s = 0; s < 60; s++) await page.mouse.move(nb.x + 30 + s * 4, nb.y + 14 + s * 2)
  await page.mouse.up()
  const fps = await page.evaluate(() => {
    const w = window as unknown as { __frames: number[]; __stop: boolean }
    w.__stop = true
    const f = w.__frames
    return ((f.length - 1) * 1000) / (f[f.length - 1] - f[0])
  })
  console.log(`[canvas-perf] 200 nodes drag: ${fps.toFixed(1)} fps`)
  expect(fps).toBeGreaterThan(30)
})

test('input and review outlets only offer executable edge kinds', async ({ page }) => {
  const store = freshStore()
  await openEditor(page, store)
  await startFromTemplate(page)
  const outlets = [['e_input_clarify', 'success'], ['e_test_pass', 'success'], ['e_test_fail', 'rollback']] as const
  const select = page.getByTestId('edge-kind-select')
  const edit = async (edge: string) => {
    await hoverEdge(page, edge)
    await page.getByTestId(`canvas-edge-mid-${edge}`).locator('[data-testid="canvas-edge-edit"], [data-testid="canvas-edge-label"]').click()
  }
  for (const [edge, kind] of outlets) {
    await edit(edge)
    await expect(select).toHaveValue(kind)
    await expect(select).toBeDisabled()
    await expect(select.locator('option')).toHaveCount(1)
    await page.getByTestId('edge-done').click()
  }

  // A stored invalid kind must remain repairable in the same editor.
  await page.getByTestId('editor-save').click()
  await expect.poll(() => store.saves).toBe(1)
  for (const [edge, kind] of outlets) {
    store.wf.edges.find((e) => e.id === edge)!.kind = kind === 'rollback' ? 'success' : 'rollback'
  }
  await page.reload()
  await expect(page.getByTestId('workflow-needs-repair')).toBeVisible()
  await expect(page.getByTestId('editor-issues')).toContainText('2 个问题')
  for (const [edge, kind] of outlets) {
    await edit(edge)
    await expect(select).toBeEnabled()
    await select.selectOption(kind)
    await expect(select).toBeDisabled()
    await page.getByTestId('edge-done').click()
  }
  await expect(page.getByTestId('workflow-needs-repair')).toHaveCount(0)
  await expect(page.getByTestId('editor-issues')).toContainText('没有问题')
  await page.getByTestId('editor-save').click()
  await expect.poll(() => store.saves).toBe(2)
  for (const [edge, kind] of outlets) {
    expect(store.wf.edges.find((e) => e.id === edge)!.kind || 'success').toBe(kind)
  }
})
