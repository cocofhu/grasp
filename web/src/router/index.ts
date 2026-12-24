import { createRouter, createWebHistory, type RouteRecordRaw, type RouterHistory } from 'vue-router'
import { updateDocumentTitle } from '@/plugins/api/shared/locale'
import { installAuthGuard } from '@/lib/shared/authGuard'
import { installRoutePendingGuards } from '@/lib/shared/routePending'
import { featurePlugins } from '@/plugins/registry.generated'

function pageRoutes(): RouteRecordRaw[] {
  return featurePlugins.pages.map(({ path, name, titleKey, layout, load }) => {
    const meta = { titleKey }
    // Only host-approved layouts may skip session authentication.
    if (layout === 'embed') Object.assign(meta, { public: true, bare: true, previewFrame: true })
    if (layout === 'login') Object.assign(meta, { public: true, bare: true })
    if (layout === 'full') Object.assign(meta, { full: true })
    return { path, name, component: load, meta }
  })
}

const home = featurePlugins.home
if (!home) throw new Error('Missing Web home page')

const routes: RouteRecordRaw[] = [
  ...pageRoutes(),
  { path: '/', redirect: home },
  { path: '/:pathMatch(.*)*', redirect: { path: home, query: {}, hash: '' } },
]

/** Shared production route table for the app and browser acceptance harnesses. */
export function createAppRouter(history: RouterHistory = createWebHistory()) {
  const instance = createRouter({ history, routes, scrollBehavior: () => ({ top: 0 }) })
  installRoutePendingGuards(instance)
  installAuthGuard(instance)
  instance.afterEach((to) => updateDocumentTitle(to.meta.titleKey as string | undefined))
  return instance
}

export const router = createAppRouter()
