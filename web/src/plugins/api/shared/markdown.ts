import { Marked, Renderer, Tokenizer, marked } from 'marked'
import type { Tokens } from 'marked'
import DOMPurify from 'dompurify'
import hljs from 'highlight.js/lib/common'
import { computed } from 'vue'
import { iconDefinitions } from '@/lib/icons/catalog'
import { copyToClipboard } from './copyToClipboard'
import { escapeHtml } from './highlightJson'
import { i18n } from './i18n'
import { ensureMarkdownMermaid } from './markdownMermaid'

marked.setOptions({ breaks: true, gfm: true })

/**
 * RFC 3986 unreserved + reserved + "%". GFM bare links otherwise consume
 * every non-space after the host, so CJK and fullwidth punctuation stick
 * to the anchor. `]` is first so it stays literal inside the class.
 */
const BARE_URL_CHAR = /[[\]A-Za-z0-9._~:/?#@!$&'()*+,;=%-]/
const BARE_URL_SCHEME = /^(?:(?:ftp|https?):\/\/|www\.)/i
/** marked 15 GFM `_backpedal`: drop trailing ASCII punctuation, keep balanced parens. */
const BARE_URL_BACKPEDAL =
  /(?:[^?!.,:;*_'"~()&]+|\([^)]*\)|&(?![a-zA-Z0-9]+;$)|[?!.,:;*_'"~)]+(?!$))+/
/** marked's host shape, plus an IPv6 literal such as `[::1]`. */
const BARE_URL_HOST = /^(?:\[[0-9A-Fa-f:.]+\]|(?:[A-Za-z0-9-]+\.?)+)/

/**
 * Truncate a bare URL at the first non-URL character, then apply marked's
 * trailing-punctuation backpedal. Returns false so email autolinks still
 * use marked's own `url` tokenizer.
 */
function truncateBareUrl(src: string) {
  const scheme = BARE_URL_SCHEME.exec(src)
  if (!scheme) return false
  let end = scheme[0].length
  while (end < src.length && BARE_URL_CHAR.test(src.charAt(end))) end++
  if (end === scheme[0].length) return false

  let raw = src.slice(0, end)
  let prev = ''
  do {
    prev = raw
    raw = BARE_URL_BACKPEDAL.exec(raw)?.[0] ?? ''
  } while (raw !== prev)

  const trimmed = BARE_URL_SCHEME.exec(raw)
  if (!trimmed || !BARE_URL_HOST.test(raw.slice(trimmed[0].length))) return false

  // `www.` keeps marked's existing href prefix; the visible text stays as written.
  const href = trimmed[0] === 'www.' ? `http://${raw}` : raw
  return {
    type: 'link' as const,
    raw,
    text: raw,
    href,
    tokens: [{ type: 'text' as const, raw, text: raw }],
  }
}

/**
 * Han, kana, hangul and CJK / fullwidth punctuation. Curly quotes, `…` and `—`
 * are left out because English uses them too; they still count as punctuation.
 */
const CJK_CHAR =
  /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}\p{Script=Bopomofo}\u3000-\u303F\uFF00-\uFFEF]/u
const PUNCT = /[\p{P}\p{S}]/u
const SPACE = /\s/u
const LOW_SURROGATE = /^[\uDC00-\uDFFF]$/
const ASTERISK_RUN = /\*+/g

function charAfter(s: string, i: number): string {
  const cp = s.codePointAt(i)
  return cp === undefined ? '' : String.fromCodePoint(cp)
}

function charBefore(s: string, i: number): string {
  return Array.from(s.slice(Math.max(0, i - 2), i)).pop() ?? ''
}

/** CommonMark left-flanking. */
function strictOpen(prev: string, next: string): boolean {
  if (!next || SPACE.test(next)) return false
  return !PUNCT.test(next) || !prev || SPACE.test(prev) || PUNCT.test(prev)
}

/** CommonMark right-flanking. */
function strictClose(prev: string, next: string): boolean {
  if (!prev || SPACE.test(prev)) return false
  return !PUNCT.test(prev) || !next || SPACE.test(next) || PUNCT.test(next)
}

/** Left-flanking, also when the punctuation after the run is CJK or follows CJK text. */
function canOpen(prev: string, next: string): boolean {
  return strictOpen(prev, next) || (PUNCT.test(next) && (CJK_CHAR.test(prev) || CJK_CHAR.test(next)))
}

/** Right-flanking, also when the punctuation before the run is CJK or precedes CJK text. */
function canClose(prev: string, next: string): boolean {
  return strictClose(prev, next) || (PUNCT.test(prev) && (CJK_CHAR.test(prev) || CJK_CHAR.test(next)))
}

/**
 * CommonMark will not close `**结论：**正文` or open `是**“关键”**步骤`:
 * a delimiter touching punctuation needs whitespace or punctuation on its
 * other side, which Chinese text never has. Runs only after marked's own
 * emStrong fails, and only takes a pair whose opener or closer needs the
 * relaxed rule; when both are valid CommonMark, marked rejected the pair for
 * another reason (e.g. an unmatched opener), so its result stands.
 */
function cjkEmStrong(
  this: Tokenizer,
  src: string,
  maskedSrc: string,
  prevChar = '',
): Tokens.Em | Tokens.Strong | undefined {
  const native = Tokenizer.prototype.emStrong.call(this, src, maskedSrc, prevChar)
  if (native) return native

  // marked retries from the second `*` of a failed `**`; that is not a new run.
  if (prevChar === '*') return
  const open = /^\*{1,2}(?!\*)/.exec(src)
  if (!open) return
  const n = open[0].length
  const full = maskedSrc ?? src
  const masked = full.slice(-src.length)
  // marked passes one UTF-16 unit; recover a supplementary-plane Han character.
  const prev = LOW_SURROGATE.test(prevChar) ? charBefore(full, full.length - src.length) || prevChar : prevChar
  const first = charAfter(src, n)
  if (!canOpen(prev, first)) return
  const openStrict = strictOpen(prev, first)

  // Same-length runs nest like CommonMark: an inner opener takes the next closer.
  let depth = 0
  ASTERISK_RUN.lastIndex = n
  let run: RegExpExecArray | null
  while ((run = ASTERISK_RUN.exec(masked)) !== null) {
    if (run[0].length !== n) continue
    const at = run.index
    const before = charBefore(src, at)
    const after = charAfter(src, at + n)
    if (!canClose(before, after)) {
      if (canOpen(before, after)) depth++
      continue
    }
    if (depth > 0) {
      depth--
      continue
    }
    if (openStrict && strictClose(before, after)) return
    const text = src.slice(n, at)
    return {
      type: n === 2 ? 'strong' : 'em',
      raw: src.slice(0, at + n),
      text,
      tokens: this.lexer.inlineTokens(text),
    }
  }
}

/** Closing fence line: same character as the opener, at least as long. */
function isClosedFence(raw: string): boolean {
  const lines = raw.replace(/\n+$/, '').split('\n')
  if (lines.length < 2) return false
  const open = /^ {0,3}(`{3,}|~{3,})/.exec(lines[0])
  const close = /^ {0,3}(`{3,}|~{3,})[ \t]*$/.exec(lines[lines.length - 1])
  return !!open && !!close && close[1][0] === open[1][0] && close[1].length >= open[1].length
}

const copyCodeLabel = computed(() => i18n.global.t('common.markdown.copyCode', 'Copy code'))
const copyReset = new WeakMap<HTMLButtonElement, number>()
let copyListenerInstalled = false

function codeCopyIcon(name: 'copy' | 'check'): string {
  const { body, viewBox, strokeWidth } = iconDefinitions[name]
  return `<svg aria-hidden="true" data-icon="${name}" width="15" height="15" viewBox="${viewBox}" fill="none" stroke="currentColor" stroke-width="${strokeWidth}" stroke-linecap="round" stroke-linejoin="round">${body}</svg>`
}

const codeCopyIcons = codeCopyIcon('copy') + codeCopyIcon('check')

async function onCopyCode(event: MouseEvent) {
  if (!(event.target instanceof Element)) return
  const button = event.target.closest<HTMLButtonElement>('button.md-code-copy')
  const code = button?.closest('pre.md-code-block')?.querySelector(':scope > code')
  const status = button?.parentElement?.querySelector('.md-code-status')
  if (!button || !code || !status || button.dataset.copyState === 'pending') return

  window.clearTimeout(copyReset.get(button))
  status.textContent = ''
  button.dataset.copyState = 'pending'
  const copied = await copyToClipboard(code.textContent ?? '')
  if (!button.isConnected) return

  button.dataset.copyState = copied ? 'copied' : 'failed'
  status.textContent = copied
    ? i18n.global.t('common.markdown.copied', 'Copied')
    : i18n.global.t('common.toast.copyFailed', 'Copy failed')
  copyReset.set(button, window.setTimeout(() => {
    delete button.dataset.copyState
    status.textContent = ''
    copyReset.delete(button)
  }, 1800))
}

/**
 * Closed Mermaid fences are hydrated as diagrams. Other code blocks keep
 * source text in <code> so the same copy action works with or without highlighting.
 */
function renderCode({ lang, raw, text }: Tokens.Code): string {
  const language = /^\S+/.exec(lang ?? '')?.[0].toLowerCase()
  if (language === 'mermaid' && isClosedFence(raw)) {
    ensureMarkdownMermaid()
    return `<pre class="md-mermaid"><code class="language-mermaid">${escapeHtml(text.replace(/\n$/, ''))}</code></pre>\n`
  }

  // The click listener also covers HTML that Vue replaces while a reply streams.
  if (!copyListenerInstalled && typeof document !== 'undefined') {
    document.addEventListener('click', onCopyCode)
    copyListenerInstalled = true
  }
  const label = escapeHtml(copyCodeLabel.value)
  const toolbar = `<span class="md-code-toolbar"><span class="md-code-status" role="status"></span><button type="button" class="md-code-copy" aria-label="${label}" title="${label}">${codeCopyIcons}</button></span>`
  const languageClass = language ? ` class="language-${escapeHtml(language)}"` : ''
  // Large blocks can grow each animation frame while they stream.
  const source = language && text.length <= 32_768 && hljs.getLanguage(language)
    ? hljs.highlight(text, { language, ignoreIllegals: true }).value
    : escapeHtml(text)
  return `<pre class="md-code-block">${toolbar}<code${languageClass}>${source}</code></pre>\n`
}

marked.use({
  tokenizer: {
    url(src: string) {
      return truncateBareUrl(src)
    },
    emStrong: cjkEmStrong,
  },
  renderer: {
    code: renderCode,
  },
})

/** Max distinct source strings retained (LRU via Map insertion order). */
const CACHE_MAX = 64

const htmlCache = new Map<string, string>()
const chatHtmlCache = new Map<string, string>()

/** Test/observability: how many times marked+DOMPurify actually ran. */
let parseCount = 0

export function getMarkdownParseCount(): number {
  return parseCount
}

export function resetMarkdownParseCount(): void {
  parseCount = 0
}

export function clearMarkdownCache(): void {
  htmlCache.clear()
  chatHtmlCache.clear()
}

export function markdownCacheSize(): number {
  return htmlCache.size
}

/**
 * Render markdown → sanitized HTML with an LRU cache keyed by source text.
 * Identical inputs reuse the previous HTML and skip marked+DOMPurify.
 */
export function renderMarkdown(src: string): string {
  const source = src ?? ''
  const key = `${copyCodeLabel.value}\u0000${source}`
  const hit = htmlCache.get(key)
  if (hit !== undefined) {
    // Refresh LRU order
    htmlCache.delete(key)
    htmlCache.set(key, hit)
    return hit
  }
  parseCount += 1
  const raw = marked.parse(source, { async: false }) as string
  const html = DOMPurify.sanitize(raw)
  htmlCache.set(key, html)
  if (htmlCache.size > CACHE_MAX) {
    const oldest = htmlCache.keys().next().value
    if (oldest !== undefined) htmlCache.delete(oldest)
  }
  return html
}

/** Per-stream cache for renderMarkdownBlocks: localized token → sanitized block HTML. */
export type MarkdownBlockCache = Map<string, string>

/** Unused blocks kept beyond the live set before the cache is pruned. */
const BLOCK_SLACK = 64

/**
 * Split markdown into top-level blocks and render each one on its own.
 * While text streams only the last block keeps changing; every settled block
 * hits `cache` and returns the identical string, so Vue leaves its DOM (text
 * selection, images, diagrams) untouched instead of re-parsing the whole reply.
 */
export function renderMarkdownBlocks(src: string, cache: MarkdownBlockCache): string[] {
  const tokens = marked.lexer(src ?? '')
  const label = copyCodeLabel.value
  const out: string[] = []
  const used = new Set<string>()
  for (const tok of tokens) {
    if (tok.type === 'space') continue
    const key = `${label}\u0000${tok.type}\u0000${tok.raw}`
    let html = cache.get(key)
    if (html === undefined) {
      parseCount += 1
      const list = Object.assign([tok], { links: tokens.links }) as unknown as Parameters<typeof marked.parser>[0]
      html = DOMPurify.sanitize(marked.parser(list) as string)
      cache.set(key, html)
    }
    used.add(key)
    if (html) out.push(html)
  }
  if (cache.size > used.size + BLOCK_SLACK) {
    for (const k of cache.keys()) if (!used.has(k)) cache.delete(k)
  }
  return out
}

/**
 * Same breaks/gfm options as the shared marked instance, but raw HTML tokens
 * become text before DOMPurify. Fenced code, emphasis, lists and links stay
 * markdown. Artifact preview and node output keep using renderMarkdown.
 */
const chatMarked = new Marked({ breaks: true, gfm: true })
chatMarked.use({
  tokenizer: {
    url(src: string) {
      return truncateBareUrl(src)
    },
    emStrong: cjkEmStrong,
  },
  renderer: {
    code: renderCode,
    html({ text }) {
      return escapeHtml(text)
    },
    image(token) {
      return Renderer.prototype.image.call(this, token).replace(/^<img /, '<img loading="lazy" decoding="async" ')
    },
    link(token) {
      return Renderer.prototype.link.call(this, token).replace(/^<a /, '<a target="_blank" rel="noopener noreferrer" ')
    },
  },
  extensions: [
    {
      name: 'tightHeading',
      level: 'block',
      // marked passes the paragraph minus its first char; a heading may only
      // interrupt it at a line start, never mid-line as in `@#815`. A digit
      // right after the hashes is an issue/PR reference (`#1304`), not a heading.
      start(src) {
        const m = /\n {0,3}#{1,6}[^\s#\d]/.exec(src)
        return m ? m.index + 1 : undefined
      },
      tokenizer(src) {
        const cap = /^ {0,3}(#{1,6})([^\s#\d].*?)(?:\n+|$)/.exec(src)
        if (!cap) return
        let text = cap[2].trim()
        if (/#$/.test(text)) {
          const trimmed = text.replace(/#+$/, '')
          if (!trimmed || / $/.test(trimmed)) text = trimmed.trim()
        }
        return {
          type: 'heading',
          raw: cap[0],
          depth: cap[1].length,
          text,
          tokens: this.lexer.inlineTokens(text),
        }
      },
    },
  ],
})

/** Raw HTML is already text here, so `target` can only come from the link renderer. */
const CHAT_SANITIZE = { ADD_ATTR: ['target', 'loading', 'decoding'] }

/**
 * ReAct assistant markdown. Script, style, iframe, noscript and xmp keep
 * their inner text instead of being deleted with the tag.
 */
export function renderChatMarkdown(src: string): string {
  const source = src ?? ''
  const key = `${copyCodeLabel.value}\u0000${source}`
  const hit = chatHtmlCache.get(key)
  if (hit !== undefined) {
    chatHtmlCache.delete(key)
    chatHtmlCache.set(key, hit)
    return hit
  }
  parseCount += 1
  const raw = chatMarked.parse(source, { async: false }) as string
  const html = DOMPurify.sanitize(raw, CHAT_SANITIZE)
  chatHtmlCache.set(key, html)
  if (chatHtmlCache.size > CACHE_MAX) {
    const oldest = chatHtmlCache.keys().next().value
    if (oldest !== undefined) chatHtmlCache.delete(oldest)
  }
  return html
}

/** Block renderer for ReAct assistant streams. Same escaping as renderChatMarkdown. */
export function renderChatMarkdownBlocks(src: string, cache: MarkdownBlockCache): string[] {
  const tokens = chatMarked.lexer(src ?? '')
  const label = copyCodeLabel.value
  const out: string[] = []
  const used = new Set<string>()
  for (const tok of tokens) {
    if (tok.type === 'space') continue
    const key = `${label}\u0000${tok.type}\u0000${tok.raw}`
    let html = cache.get(key)
    if (html === undefined) {
      parseCount += 1
      const list = Object.assign([tok], { links: tokens.links }) as unknown as Parameters<typeof chatMarked.parser>[0]
      html = DOMPurify.sanitize(chatMarked.parser(list) as string, CHAT_SANITIZE)
      cache.set(key, html)
    }
    used.add(key)
    if (html) out.push(html)
  }
  if (cache.size > used.size + BLOCK_SLACK) {
    for (const k of cache.keys()) if (!used.has(k)) cache.delete(k)
  }
  return out
}
