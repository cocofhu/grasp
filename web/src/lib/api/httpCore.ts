import { reactive } from 'vue'
import { invalidateWorkflowCatalog } from './workflowCatalogEvents'
import { invalidateModelCatalog } from './modelCatalogEvents'
import { i18n } from '../shared/i18n'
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

export function filenameFromContentDisposition(header: string | null, fallback: string): string {
  if (!header) return fallback
  const encoded = /filename\*=UTF-8''([^;]+)/i.exec(header)?.[1]
  if (encoded) {
    try {
      return decodeURIComponent(encoded)
    } catch {
      // Fall back to the plain filename.
    }
  }
  return /filename="([^"]+)"/i.exec(header)?.[1] ?? /filename=([^;]+)/i.exec(header)?.[1]?.trim() ?? fallback
}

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
  // Cookieless pages (share links, the preview-page drawer) must never bounce
  // to login when the app shell's /api calls fire before the route resolves.
  if (path.startsWith('/login') || path.startsWith('/public/') || path.startsWith('/embed/')) return
  const redirect = encodeURIComponent(path)
  window.location.assign(`/login?redirect=${redirect}`)
}

export const apiState = reactive({ online: false, checked: false })

/** 409 sandbox_busy: confirm would queue behind an orphan sandbox turn. */
export function isSandboxBusyError(e: unknown): e is Error & { status?: number; code?: string; runningOpId?: string } {
  if (!e || typeof e !== 'object') return false
  return (e as { code?: string }).code === 'sandbox_busy'
}

/**
 * 409 clarify_visit_ended: the clarify visit (run) already ended, so the reply
 * was not sent. autoRetryOnResume marks the system first message that resume
 * redelivers on its own.
 */
export function isClarifyVisitEndedError(
  e: unknown,
): e is Error & {
  status?: number
  code: 'clarify_visit_ended'
  autoRetryOnResume?: boolean
  /** Optional echo of the dropped reply (clientId/text/attachments/annotations). */
  dropped?: Record<string, unknown>
} {
  if (!e || typeof e !== 'object') return false
  return (e as { code?: string }).code === 'clarify_visit_ended'
}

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

export async function req<T>(path: string, init?: RequestInit, decode?: (response: Response) => Promise<T>): Promise<T> {
  const method = (init?.method ?? 'GET').toUpperCase()
  if (mutationsBlocked() && isMutationMethod(method)) {
    const msg = shutdownState.message || i18n.global.t('common.shutdown.notAcceptingRequests')
    showDrainToast(msg)
    throw new Error(msg)
  }

  const sentAt = Date.now()
  const res = await fetch(BASE + path, {
    credentials: 'include',
    headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
    ...init,
  })
  noteServerDate(res.headers?.get?.('date'), sentAt, Date.now())
  apiState.checked = true

  if (!res.ok) {
    if (res.status === 401 && !AUTH_WHITELIST.has(path)) {
      redirectToLogin()
      throw new Error('unauthorized')
    }
    if (res.status === 503) {
      let body: { status?: string; message?: string; error?: string } | null = null
      try {
        body = await res.json()
      } catch {
        // non-JSON 503 body
      }
      if (body?.status === 'shutting_down') {
        const msg = body.message || body.error || i18n.global.t('common.shutdown.notAcceptingRequests')
        if (isMutationMethod(method)) showDrainToast(msg)
        throw new Error(msg)
      }
    }
    if (!isDraining()) apiState.online = false
    let msg = `${res.status} ${path}`
    const extra: {
      code?: string
      runningOpId?: string
      alias?: string
      autoRetryOnResume?: boolean
      dropped?: Record<string, unknown>
      current?: Record<string, unknown>
      params?: Record<string, unknown>
      revision?: number
      field?: string
    } = {}
    try {
      const body = await res.json()
      if (body?.error) msg = body.error
      if (typeof body?.code === 'string') extra.code = body.code
      if (typeof body?.runningOpId === 'string') extra.runningOpId = body.runningOpId
      if (typeof body?.alias === 'string') extra.alias = body.alias
      if (typeof body?.autoRetryOnResume === 'boolean') extra.autoRetryOnResume = body.autoRetryOnResume
      if (body?.dropped && typeof body.dropped === 'object') extra.dropped = body.dropped
      // Typed 409s (e.g. takeover) carry the server's re-read state.
      if (body?.current && typeof body.current === 'object' && !Array.isArray(body.current)) extra.current = body.current
      if (body?.params && typeof body.params === 'object' && !Array.isArray(body.params)) extra.params = body.params
      if (typeof body?.revision === 'number') extra.revision = body.revision
      if (typeof body?.field === 'string' && body.field) extra.field = body.field
    } catch {
      // non-JSON error body; keep the status line
    }
    if (extra.code === 'secrets_key_missing') msg = i18n.global.t('common.errors.secretsKeyMissing')
    else msg = localizedErrorText(extra.code, msg)
    throw Object.assign(new Error(msg), { status: res.status, ...extra })
  }
  apiState.online = true
  const result = decode ? await decode(res) : (res.status === 204 ? undefined : await res.json()) as T
  if (writesWorkflowCatalog(method, path)) invalidateWorkflowCatalog()
  if (isMutationMethod(method) && /^(?:\/workspace\/(?:model-configurations|model-connections|credentials)(?:\/|$)|\/workspace\/(?:shared-agent-config|bootstrap-onboarding)$|\/agents(?:$|\/[^/]+$|\/[^/]+\/rename$)|\/agent-teams\/bootstrap$)/.test(path)) invalidateModelCatalog()
  return result
}

/**
 * Server error copy is Chinese and often more specific, so the Chinese UI keeps
 * it; other locales show the translation for a known error code.
 */
export function localizedErrorText(code: string | undefined, serverText: string): string {
  if (!code || i18n.global.locale.value === 'zh-CN') return serverText
  const key = `common.apiErrors.${code}`
  return i18n.global.te(key) ? i18n.global.t(key) : serverText
}

/** Successful writes that publish or change the workflow directory. */
function writesWorkflowCatalog(method: string, path: string): boolean {
  if (method === 'GET') return false
  // Onboarding creates the default workflow without touching /workflows.
  if (path === '/workspace/bootstrap-onboarding') return true
  return /^\/workflows(?:\/|$)/.test(path)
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
