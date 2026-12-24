import { getFeatures } from '@/plugins/api/features'
import type { Router } from 'vue-router'
import { authRedirectPath, getAuthState, markAuthReady, useAuth } from '@/plugins/api/composables/useAuth'

/**
 * True when this document is framed and may render only preview routes.
 * The server marks workspace pages that configured origins may embed.
 */
export function isFramed(): boolean {
  if (typeof window === 'undefined' || window.self === window.top) return false
  return document.querySelector('meta[name="grasp-workspace-framing"][content="allowed"]') === null
}

let signOutEpoch = 0

/** Let the shell paint immediately. Only the latest navigation owns its /me result. */
export function installAuthGuard(router: Router) {
  const session = getFeatures().session
  if (!session) throw new Error('Missing Web session provider')
  let navigation = 0
  router.beforeEach((to) => {
    if (isFramed() && !to.meta.previewFrame) return false
    const attempt = ++navigation
    const epoch = signOutEpoch
    const login = to.meta.public && to.name === 'login'
    if (to.meta.public && !login) return true

    const redirect = typeof to.query.redirect === 'string' ? to.query.redirect : '/'
    if (getAuthState().user) {
      if (login) return authRedirectPath(redirect)
      markAuthReady()
      return true
    }

    const current = () => attempt === navigation && epoch === signOutEpoch && !getAuthState().user
    void session.me()
      .then((me) => {
        if (!current()) return
        useAuth().setUser({ username: me.username, expiresAt: me.expires_at, isAdmin: !!me.is_admin })
        if (login) return router.replace(authRedirectPath(redirect))
      })
      .catch(() => {
        if (!current()) return
        markAuthReady()
        if (!login) return router.replace({ path: '/login', query: { redirect: to.fullPath } })
      })
    return true
  })
}

export async function signOut() {
  signOutEpoch++
  try {
    await getFeatures().session?.logout()
  } catch {
    // Clear local session state even when the server cannot be reached.
  }
  useAuth().clearUser()
  await Promise.allSettled(getFeatures().plugins.map(async ({ plugin }) => plugin.onSignOut?.()))
}
