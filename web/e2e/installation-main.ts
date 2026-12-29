import '../src/styles/global.css'
import { createApp } from 'vue'
import { createMemoryHistory } from 'vue-router'
import { i18n } from '../src/plugins/api/shared/i18n'
import { initLocale, setLocale } from '../src/plugins/api/shared/locale'
import { setTheme } from '../src/plugins/api/shared/theme'
import { vHoverInk } from '../src/plugins/api/shared/hoverInkDirective'
import { installIdleScrollbar } from '../src/lib/shared/idleScrollbar'
import type { SettingItem } from '../src/plugins/api/transport/apiTypes'
import { useAuth } from '../src/plugins/api/composables/useAuth'
import { createAppRouter } from '../src/router'
import App from '../src/App.vue'

const params = new URLSearchParams(window.location.search)
const view = params.get('view') || '/dashboard'
const memoryLocked = params.get('memory') !== 'db'
const settingsItems: SettingItem[] = [
  { key: 'sandbox_idle_ttl_minutes', value: 60, min: 1, max: 153722867, source: 'db', locked: false },
  { key: 'max_sandboxes', value: 15, min: 1, source: 'db', locked: false },
  { key: 'sandbox_memory_mb', value: 4096, min: 0, source: memoryLocked ? 'env' : 'db', locked: memoryLocked },
  { key: 'agent_idle_timeout_minutes', value: 10, min: 2, max: 120, source: 'db', locked: false },
]
const brand = { product_name: 'Grasp', home_subtitle: '让团队协调每一次交付' }
const installation: any = { name: '示例平台', description: '团队共用的执行配置', unknownModelDisplayName: '' }
const artifactFiles: any[] = params.get('artifacts') === 'empty' ? [] : Array.from({ length: 24 }, (_, index) => ({
  id: `artifact-${index + 1}`, name: index === 0 ? 'release-notes.md' : index === 1 ? 'review.json' : index === 2 ? 'page.html' : index === 3 ? 'feedback_index.json' : `implementation-${index + 1}.md`,
  kind: index === 2 ? 'html' : [1, 3].includes(index) ? 'json' : 'markdown',
  sessionId: index < 12 ? 'run-1' : index < 22 ? 'run-2' : 'session-run', sessionTitle: index < 12 ? '优化团队审批交互' : index < 22 ? '修复回归测试中的不稳定用例' : '检查发布前配置',
  sizeBytes: 2340 + index * 20, createdAt: `2026-10-20T09:${String(59-index).padStart(2, '0')}:00Z`, revision: index === 2 ? 2 : 1,
}))
if (params.get('artifacts') === 'share') artifactFiles[0].revision = 3
function artifactContent(file: any) {
  if (file.name === 'review.json') return JSON.stringify({ budget: 100, currency: 'CNY' })
  if (file.name === 'feedback_index.json') return JSON.stringify({ items: [] })
  if (file.kind === 'html') return '<!doctype html><html><body style="font-family:sans-serif;padding:32px"><h1>发布预览</h1><p>清晰的审批交互，让下一步行动更直接。</p></body></html>'
  return '# 发布说明\n\n本次更新优化了团队审批和文件浏览体验。\n\n## 已完成\n\n- 简化审批入口，明确待处理事项\n- 统一文件目录与内容预览\n- 保留可追溯的版本与执行记录\n\n## 验证结果\n\n关键路径回归通过，发布配置已检查。\n\n| 检查项 | 结果 |\n| --- | --- |\n| 团队执行 | 通过 |\n| 审批交互 | 通过 |\n| 文件导出 | 通过 |\n'
}
let artifactTreeAttempts = 0
const calls: { path: string; method: string; body?: any }[] = []
;(window as any).__installationFixture = { installation, calls, settingsItems, brand, artifactFiles }
const fetchActual = window.fetch.bind(window)
window.fetch = async (input, init) => {
  const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, window.location.origin)
  if (!url.pathname.startsWith('/api/')) return fetchActual(input, init)
  const path = url.pathname.slice(4)
  if (params.get('artifacts') === 'json' && (path.startsWith('/artifacts') || path.startsWith('/conversations/'))) {
    return fetchActual(input, init)
  }
  const method = init?.method || 'GET'
  let body: any
  try { body = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined } catch { /* fixture request has no JSON body */ }
  calls.push({ path: url.pathname, method, body })
  let data: any = { status: 'ok' }
  if (path === '/installation') { if (method !== 'GET') Object.assign(installation, body); data = installation }
  else if (path === '/projects') data = {projects:[{ id: 'notes', name: 'Notes', defaultSpaceId: 'root', spaces: [{ id: 'root', projectId: 'notes', taskId: 'baseline', kind: 'default', revision: 1, name: 'Notes', repos: [], ready: true }] }]}
  else if (path === '/artifacts') {
    if (params.get('artifacts') === 'fail' && artifactTreeAttempts++ === 0) return new Response('{}',{status:503})
    const query = (url.searchParams.get('q') || '').toLocaleLowerCase()
    const items = artifactFiles.filter(file => (!url.searchParams.has('sessionId') || file.sessionId === url.searchParams.get('sessionId')) && [file.name, file.sessionTitle].some(value => value.toLocaleLowerCase().includes(query)))
    data = { items, total: url.searchParams.has("groupBy") ? new Set(items.map(file => file.sessionId)).size : items.length, page: 1, pageSize: 20 }
  }
  else if (params.get('artifacts') === 'share' && path.startsWith('/conversations/')) return fetchActual(input, init)
  else if (params.get('artifacts') === 'share' && path === '/artifacts/artifact-1/versions') {
    data = [1, 2].map(revision => ({ ...artifactFiles[0], artifactId: 'artifact-1', revision }))
  }
  else if (params.get('artifacts') === 'share' && path === '/artifacts/artifact-1/versions/2/content') {
    data = { ...artifactFiles[0], artifactId: 'artifact-1', revision: 2, content: '历史稿 v2' }
  }
  else if (/^\/artifacts\/[^/]+\/versions$/.test(path)) data = []
  else if (/^\/artifacts\/[^/]+\/content$/.test(path)) { const file = artifactFiles.find(file => file.id === path.split('/')[2]); data = { ...file, content: artifactContent(file) } }
  else if (/^\/artifacts\/[^/]+$/.test(path) && method === 'DELETE') { const index = artifactFiles.findIndex(file => file.id === path.split('/')[2]); if (index >= 0) artifactFiles.splice(index, 1); return new Response(null, { status: 204 }) }
  else if (path === '/agents') data = [{ name: 'manager', description: '协调团队与执行团队', acpBackend: 'opencode', configRoot: '/config', workspaceDir: '/workspace', env: {}, mcp: [], capabilities: { outlets: [] } }]
  else if (path === '/repositories') data = []
  else if (path === '/conversations') {
    const sessions = [...new Set(artifactFiles.map(file => file.sessionId))].map(id => ({
      id, title: artifactFiles.find(file => file.sessionId === id).sessionTitle,
      agentName: 'Conversation', status: 'closed', projectId: 'notes', spaceId: 'root',
    }))
    if (params.get('artifacts') === 'share') {
      for (const chat of sessions) {
        if (chat.id !== 'run-1') chat.spaceId = 'review'
        if (chat.id === 'session-run') Object.assign(chat, { sourceSessionId: 'run-2' })
      }
    }
    data = { sessions, maxSandboxes: 15, usedSandboxes: 0 }
  }
  else if (path === '/installation/credentials') data = { items: [] }
  else if (path === '/installation/shared-agent-config') data = { env: {}, mcp: [], files: [], acpBackend: 'opencode', configRoot: '/config', workspaceDir: '/workspace' }
  else if (path === '/settings') {
    if (method !== 'GET') {
      if (body.sandbox_memory_mb > 0 && body.sandbox_memory_mb < 1024) {
        return Response.json({
          id: 'Identity.SettingMemoryTooSmall',
          kind: 'InvalidArgument',
          code: 'setting_memory_too_small',
          message: 'sandbox memory must be 0 (follow the gateway) or at least 1024 MiB',
        }, { status: 400 })
      }
      for (const item of settingsItems) if (!item.locked && body[item.key] !== undefined) item.value = body[item.key]
      if (body.brand_product_name !== undefined) brand.product_name = body.brand_product_name
      if (body.brand_home_subtitle !== undefined) brand.home_subtitle = body.brand_home_subtitle
    }
    data = { items: settingsItems, brand }
  }
  else if (path === '/settings/brand') data = brand
  else if (path === '/sandboxes/capacity') data = { used: 0, limit: settingsItems.find(item => item.key === 'max_sandboxes')?.value || 15 }
  else if (path === '/sandboxes') data = []
  else if (path === '/notifications') data = { items: [], total: 0, allCount: 0, unreadCount: 0, readCount: 0, page: 1, pageSize: 20 }
  else if (path.startsWith('/installation/')) data = { items: [], total: 0, page: 1, pageSize: 20 }
  else if (path === '/auth/me' && view === '/login') return new Response(null, { status: 401 })
  else if (path === '/auth/me') data = { username: 'installation-preview', expires_at: '2099-01-01T00:00:00Z', is_admin: true }
  else if (path === '/auth/setup') data = { required: false }
  else if (path === '/admin/accounts') data = [{ username: 'installation-preview', is_admin: true, disabled: false }]
  else if (path === '/health') data = { status: 'ok', accepting: true }
  return new Response(JSON.stringify(data), { status: 200, headers: { 'content-type': 'application/json' } })
}

async function bootstrap() {
  installIdleScrollbar()
  await initLocale()
  await setLocale(params.get('lang') === 'en' ? 'en' : 'zh-CN')
  setTheme(params.get('theme') === 'dark' ? 'dark' : 'light')
  if (view !== '/login') useAuth().setUser({ username: 'installation-preview', expiresAt: '2099-01-01T00:00:00Z', isAdmin: true })
  const router = createAppRouter(createMemoryHistory())
  await router.push(view)
  await router.isReady()
  createApp(App).directive('hover-ink', vHoverInk).use(i18n).use(router).mount('#app')
}
void bootstrap()
