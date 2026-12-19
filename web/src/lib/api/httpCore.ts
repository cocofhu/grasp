import { reactive } from 'vue'
import { invalidateModelCatalog } from './modelCatalogEvents'
import { responseError } from './apiErrors'
import { acceptLanguage, i18n } from '../shared/i18n'
import {
  isDraining,
  isMutationMethod,
  mutationsBlocked,
  showDrainToast,
  shutdownState,
} from '../composables/useShutdownState'

// API base: configurable via VITE_API_BASE, defaults to same-origin /api.
// The app is purely API-driven (no bundled mock data); on error views show
// an empty/error state.
export const BASE = ((import.meta as any).env?.VITE_API_BASE ?? '/api').replace(/\/$/, '')

/** Browser URL for a stored attachment (`blob:{id}` → `/api/blobs/{id}`). */
export function blobContentUrl(ref: string): string {
  const id = String(ref || '').trim().replace(/^blob:/, '')
  if (!id) return ''
  return `${BASE}/blobs/${encodeURIComponent(id)}`
}

const AUTH_WHITELIST = new Set(['/auth/login', '/auth/logout', '/auth/me', '/auth/setup', '/health', '/live'])

export function redirectToLogin() {
  if (typeof window === 'undefined') return
  const path = window.location.pathname + window.location.search
  // The embedded preview drawer uses a bearer token and must never bounce
  // to login when the app shell's /api calls fire before the route resolves.
  if (path.startsWith('/login') || path.startsWith('/embed/')) return
  const redirect = encodeURIComponent(path)
  window.location.assign(`/login?redirect=${redirect}`)
}

export const apiState = reactive({ online: false, checked: false })

/**
 * Server clock offset (server − client, ms) from the HTTP Date header, so
 * "elapsed since <server timestamp>" is not skewed by the client's clock.
 * Date has 1s resolution; +500ms centres it and the request midpoint stands
 * in for the moment it was stamped. 0 until a response carries Date.
 */
let serverClockOffsetMs = 0
export function noteServerDate(date: string | null | undefined, sentAt: number, receivedAt: number): void {
  if (!date) return
  const server = Date.parse(date)
  if (!Number.isFinite(server)) return
  serverClockOffsetMs = server + 500 - (sentAt + receivedAt) / 2
}
/** Client time corrected to the server clock (see noteServerDate). */
export function serverNow(): number {
  return Date.now() + serverClockOffsetMs
}

export async function req<T>(path: string, init?: RequestInit): Promise<T> {
  const method = (init?.method ?? 'GET').toUpperCase()
  if (mutationsBlocked() && isMutationMethod(method)) {
    const msg = shutdownState.message || i18n.global.t('common.shutdown.notAcceptingRequests')
    showDrainToast(msg)
    throw Object.assign(new Error(msg), { code: 'server_halting' })
  }

  const sentAt = Date.now()
  const res = await fetch(BASE + path, {
    credentials: 'include',
    ...init,
    headers: { 'Content-Type': 'application/json', ...acceptLanguage(), ...(init?.headers || {}) },
  })
  noteServerDate(res.headers?.get?.('date'), sentAt, Date.now())
  apiState.checked = true

  if (!res.ok) {
    const loginRequired = res.status === 401 && !AUTH_WHITELIST.has(path)
    const error = await responseError(res, loginRequired ? i18n.global.t('errors.authentication_required') : `${res.status} ${path}`)
    if (loginRequired) {
      redirectToLogin()
    } else if (res.status === 503 && error.code === 'server_halting') {
      error.message = i18n.global.t('common.shutdown.notAcceptingRequests')
      if (isMutationMethod(method)) showDrainToast(error.message)
    } else if (!isDraining()) {
      apiState.online = false
    }
    throw error
  }
  apiState.online = true
  const result = res.status === 204 ? undefined : await res.json()
  if (isMutationMethod(method) && /^(?:\/installation\/(?:model-configurations|model-connections|credentials)(?:\/|$)|\/workspace\/(?:shared-agent-config|bootstrap-onboarding)$|\/agents(?:$|\/[^/]+$|\/[^/]+\/rename$)|\/agent-teams\/bootstrap$)/.test(path)) invalidateModelCatalog()
  return result as T
}

// origin resolves the API origin (absolute VITE_API_BASE, else same-origin).
export function origin(): string {
  if (/^https?:\/\//.test(BASE)) return BASE.replace(/\/api$/, '')
  return window.location.origin
}

// wsUrl builds a ws(s):// URL for an API path under BASE.
export function wsUrl(path: string): string {
  let base = BASE
  if (!/^https?:\/\//.test(base)) base = window.location.origin + base
  return base.replace(/^http/, 'ws') + path
}

// rootWsUrl builds a ws(s):// URL for a site-root path (not under the /api base).
export function rootWsUrl(path: string): string {
  return window.location.origin.replace(/^http/, 'ws') + path
}
