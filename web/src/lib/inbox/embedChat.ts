import { readErrorBody, responseError } from '@/lib/api/apiErrors'
import type { components } from '@/lib/api/generated/openapi'
import { acceptLanguage } from '@/lib/shared/i18n'
import { isLoopbackHostname, publicShareErrorText } from '@/lib/inbox/gateShareLink'
import type { AppPreviewPickPayload } from '@/lib/shared/previewPickUrl'
import type { ThemeName } from '@/lib/shared/theme'
import type { AppLocale } from '@/lib/shared/locale'
import type { InjectionKey } from 'vue'

/** Must match server handlers.headerEmbedRequest. */
const EMBED_REQUEST_HEADER = 'X-Grasp-Embed'
const STORAGE_PREFIX = 'grasp.embed.'

export const EMBED_PICK_MESSAGE = 'grasp-embed:pick'
/** Preview composers can ask their host page to pick an element as chat context. */
export const EMBED_PICK_REQUEST_MESSAGE = 'grasp-embed:pick-request'
export const EMBED_PAGE_PICK_KEY: InjectionKey<() => void> = Symbol('embed-page-pick')
export const EMBED_READY_MESSAGE = 'grasp-embed:ready'
export const EMBED_THEME_MESSAGE = 'grasp-embed:theme'
/** Drawer → page: Grasp UI language (`zh-CN` | `en`) so the page toolbar matches the app. */
export const EMBED_LANG_MESSAGE = 'grasp-embed:lang'
/**
 * Drawer → page: open, replace, or close the page-level image window.
 * The message carries the action and display name only — never the picture address.
 */
export const EMBED_IMAGE_MESSAGE = 'grasp-embed:image'
/**
 * Drawer → page: open, replace, or close the page-level single-demo window.
 * The message carries the action and option label only — never the demo HTML.
 */
export const EMBED_DEMO_MESSAGE = 'grasp-embed:demo'
/** Drawer → page: `{ok:false}` when the drawer session is invalid, expired or revoked. */
export const EMBED_SESSION_MESSAGE = 'grasp-embed:session'
/** Page ↔ drawer: capability announce / stop (page → drawer), toggle state (drawer → page). */
export const EMBED_CONTROL_MESSAGE = 'grasp-embed:control'
/** Drawer → page: run a page command. */
export const EMBED_CMD_MESSAGE = 'grasp-embed:cmd'
/** Page → drawer: result of a page command. */
export const EMBED_CMD_RESULT_MESSAGE = 'grasp-embed:cmd-result'
export const PAGE_CONTROL_CAP = 'page-control'

export type EmbedTicket = components['schemas']['EmbedTicket']

export type EmbedSession = {
  token: string
  expiresAt: string
  kind?: 'solo' | 'app-preview' | 'session' | 'share'
  locale?: AppLocale
}

type RedeemResponse = Omit<EmbedSession, 'kind'> & { kind?: string; runId?: string; nodeId?: string; error?: string }

/**
 * Host the reviewer's browser can open. Docker publishes the preview on every
 * interface when bindIP is loopback, but the stored direct URL still says
 * 127.0.0.1. A page opened at a real host must use that host and the same port.
 */
export function directPreviewReachableUrl(directUrl: string, pageHost?: string): string {
  const raw = directUrl.trim()
  if (!raw) return directUrl
  let u: URL
  try {
    u = new URL(raw)
  } catch {
    return directUrl
  }
  if (!isLoopbackHostname(u.hostname)) return directUrl
  const host = (pageHost ?? (typeof window !== 'undefined' ? window.location.hostname : '')).trim()
  if (!host || isLoopbackHostname(host)) return directUrl
  u.hostname = host
  return u.toString()
}

/** Direct preview URL carrying a drawer ticket for the in-page pick script (preview-pick.js). */
export function directPreviewEmbedUrl(directUrl: string, t: EmbedTicket, theme: ThemeName, lang?: string, shared = false): string {
  const base = directPreviewReachableUrl(directUrl).split('#')[0]
  const q = new URLSearchParams({ run: t.runId, node: t.nodeId, ticket: t.ticket, theme })
  if (lang) q.set('lang', lang)
  if (shared) q.set('shared', '1')
  return `${base}#__grasp_embed&${q.toString()}`
}

function hashParams(hash: string): URLSearchParams {
  return new URLSearchParams((hash || '').replace(/^#/, ''))
}

export function parseEmbedTicketFromHash(hash: string): string {
  return hashParams(hash).get('ticket')?.trim() || ''
}

function asTheme(v: unknown): ThemeName | null {
  return v === 'dark' || v === 'light' ? v : null
}

export function parseEmbedThemeFromHash(hash: string): ThemeName | null {
  return asTheme(hashParams(hash).get('theme'))
}

export function parseEmbedLocaleFromHash(hash: string): AppLocale | null {
  const lang = hashParams(hash).get('lang')
  return lang === 'zh-CN' || lang === 'en' ? lang : null
}

export function parseEmbedThemeMessage(data: unknown): ThemeName | null {
  if (!data || typeof data !== 'object') return null
  const m = data as { type?: unknown; theme?: unknown }
  return m.type === EMBED_THEME_MESSAGE ? asTheme(m.theme) : null
}

function storageKey(runId: string, nodeId: string): string {
  return `${STORAGE_PREFIX}${runId}.${nodeId}`
}

export function loadEmbedSession(runId: string, nodeId: string, now = Date.now(), shared = false): EmbedSession | null {
  try {
    // localStorage, not sessionStorage: a new tab at the same preview address
    // reuses the drawer session instead of needing a fresh ticket.
    const raw = (shared ? sessionStorage : localStorage).getItem(storageKey(runId, nodeId))
    if (!raw) return null
    const s = JSON.parse(raw) as Partial<EmbedSession>
    if (typeof s.token !== 'string' || !s.token || typeof s.expiresAt !== 'string') return null
    if (Date.parse(s.expiresAt) <= now) {
      clearEmbedSession(runId, nodeId, shared)
      return null
    }
    if (shared !== (s.kind === 'app-preview')) return null
    return { token: s.token, expiresAt: s.expiresAt, ...embedKind(s.kind),
      ...(s.locale === 'zh-CN' || s.locale === 'en' ? { locale: s.locale } : {}) }
  } catch {
    return null
  }
}

export function saveEmbedSession(runId: string, nodeId: string, s: EmbedSession): void {
  try {
    const storage = s.kind === 'app-preview' ? sessionStorage : localStorage
    storage.setItem(storageKey(runId, nodeId), JSON.stringify(s))
  } catch {
    // Storage blocked (third-party iframe policy): the session lasts until reload.
  }
}

export function clearEmbedSession(runId: string, nodeId: string, shared = false): void {
  try {
    const storage = shared ? sessionStorage : localStorage
    storage.removeItem(storageKey(runId, nodeId))
  } catch {
    // ignore
  }
}

/** Drop every drawer token. Call on main-app logout so a later browser user cannot reuse them. */
export function clearAllEmbedSessions(): void {
  try {
    const keys: string[] = []
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i)
      if (k && k.startsWith(STORAGE_PREFIX)) keys.push(k)
    }
    for (const k of keys) localStorage.removeItem(k)
  } catch {
    // ignore
  }
}

/** Trade a one-shot ticket for a drawer token. Resolves null when the ticket is spent or unknown. */
export async function redeemEmbedTicket(ticket: string, runId: string, nodeId: string): Promise<EmbedSession | null> {
  const endpoint = ticket.startsWith('gdt_') ? '/embed-api/drawer/session' : '/embed-api/session'
  const res = await fetch(endpoint, {
    method: 'POST',
    credentials: 'omit',
    headers: { 'Content-Type': 'application/json', [EMBED_REQUEST_HEADER]: '1', ...acceptLanguage() },
    body: JSON.stringify({ ticket }),
  })
  if (res.status === 401) return null
  if (!res.ok) throw await responseError(res, String(res.status))
  const body = (await res.json()) as RedeemResponse
  if (!body.token || body.runId !== runId || body.nodeId !== nodeId) return null
  return { token: body.token, expiresAt: body.expiresAt, ...embedKind(body.kind) }
}

function embedKind(kind?: string): Pick<EmbedSession, 'kind'> {
  return kind === 'solo' || kind === 'app-preview' || kind === 'session' || kind === 'share' ? { kind } : {}
}

export type EmbedControlMessage = { caps?: string[]; tab?: string; stop?: boolean }

export function parseEmbedControlMessage(data: unknown): EmbedControlMessage | null {
  if (!data || typeof data !== 'object') return null
  const m = data as { type?: unknown; caps?: unknown; tab?: unknown; stop?: unknown }
  if (m.type !== EMBED_CONTROL_MESSAGE) return null
  const out: EmbedControlMessage = {}
  if (Array.isArray(m.caps)) out.caps = m.caps.filter((c): c is string => typeof c === 'string')
  if (typeof m.tab === 'string') out.tab = m.tab
  if (m.stop === true) out.stop = true
  return out
}

export type EmbedCmdResult = {
  nonce: string
  ok: boolean
  code?: string
  params?: Record<string, unknown>
  error?: string
  note?: string
  state?: Record<string, unknown>
}

export function parseEmbedCmdResult(data: unknown): EmbedCmdResult | null {
  if (!data || typeof data !== 'object') return null
  const m = data as Record<string, unknown>
  if (m.type !== EMBED_CMD_RESULT_MESSAGE || typeof m.nonce !== 'string' || !m.nonce) return null
  const str = (v: unknown) => (typeof v === 'string' ? v : undefined)
  const record = (v: unknown) => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : undefined)
  return { nonce: m.nonce, ok: m.ok === true, code: str(m.code), params: record(m.params), error: str(m.error), note: str(m.note), state: record(m.state) }
}

function pageControlKey(runId: string, nodeId: string): string {
  return `${STORAGE_PREFIX}pagectl.${runId}.${nodeId}`
}

/**
 * Toggle is kept per browser tab: tab is the page's per-tab id, so a tab that
 * inherited a copy of sessionStorage (window.open) starts with control off.
 */
export function loadPageControl(runId: string, nodeId: string, tab: string): boolean {
  try {
    const raw = sessionStorage.getItem(pageControlKey(runId, nodeId))
    if (!raw) return false
    const s = JSON.parse(raw) as { on?: unknown; tab?: unknown }
    if (s.on === true && typeof s.tab === 'string' && s.tab && s.tab === tab) return true
    sessionStorage.removeItem(pageControlKey(runId, nodeId))
    return false
  } catch {
    return false
  }
}

export function savePageControl(runId: string, nodeId: string, tab: string, on: boolean): void {
  try {
    if (on && tab) sessionStorage.setItem(pageControlKey(runId, nodeId), JSON.stringify({ on: true, tab }))
    else sessionStorage.removeItem(pageControlKey(runId, nodeId))
  } catch {
    // Storage blocked: the toggle lasts until reload.
  }
}

/** Validate a pick relayed by the preview page before it becomes an annotation. */
export function parseEmbedPickMessage(data: unknown): AppPreviewPickPayload | null {
  if (!data || typeof data !== 'object') return null
  const m = data as { type?: unknown; payload?: unknown }
  if (m.type !== EMBED_PICK_MESSAGE || !m.payload || typeof m.payload !== 'object') return null
  const p = m.payload as Record<string, unknown>
  if (typeof p.selector !== 'string' || !p.selector.trim()) return null
  const str = (v: unknown) => (typeof v === 'string' ? v : undefined)
  return {
    selector: p.selector,
    tagName: str(p.tagName) || '',
    outerHTML: str(p.outerHTML) || '',
    text: str(p.text),
    url: str(p.url),
  }
}

export function previewSessionRequest(base: string, token: string, onExpired?: () => void) {
  return async function request<T>(path: string, init?: RequestInit, decode: (res: Response) => Promise<T> = res => res.json()): Promise<T> {
    const res = await fetch(base + path, {
      ...init,
      credentials: 'omit',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json', ...acceptLanguage() },
    })
    if (res.status === 401) onExpired?.()
    if (!res.ok) {
      const body = await readErrorBody(res)
      throw Object.assign(new Error(publicShareErrorText(body ?? {}, String(res.status))), {
        status: res.status,
        code: body?.code,
        params: body?.params,
      })
    }
    return decode(res)
  }
}
