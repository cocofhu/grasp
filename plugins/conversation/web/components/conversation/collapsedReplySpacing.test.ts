import { existsSync, readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'
import { describe, expect, it } from 'vitest'

const here = dirname(fileURLToPath(import.meta.url))
const timeline = readFileSync(join(here, 'AgentTimeline.vue'), 'utf8')
const tools = readFileSync(join(here, 'agentToolGroup.css'), 'utf8')
const chat = readFileSync(join(here, '../../../../../web/src/styles/chat.css'), 'utf8')

function block(css: string, selector: string): string {
  const found = css.match(new RegExp(`${selector}\\s*\\{[^}]*\\}`, 's'))
  expect(found, selector).not.toBeNull()
  return found![0]
}

function sfcStyle(source: string): string {
  const found = source.match(/<style scoped>([\s\S]*?)<\/style>/)
  expect(found).not.toBeNull()
  return found![1].replace(/:deep\(([^)]+)\)/g, '$1')
}

describe('collapsed reply spacing', () => {
  const style = timeline.slice(timeline.indexOf('<style scoped>'))

  it('keeps process fold rows at the desktop 20px height on coarse pointers', () => {
    const thought = block(style, '\\.agent-thought-summary')
    expect(thought).toContain('height: 32px')
    expect(thought).toContain('min-height: 32px')
    expect(thought).toContain('max-height: 32px')
    expect(thought).toContain('line-height: 32px')
    expect(thought).toContain('font-size: var(--process-size)')

    const chatSummary = block(chat, '\\.chat-thought-summary')
    expect(chatSummary).toContain('height: 20px')
    expect(chatSummary).toContain('min-height: 20px')
    expect(chatSummary).toContain('max-height: 20px')

    const toolsHead = block(tools, '\\.agent-tools-head')
    expect(toolsHead).toContain('height: 20px')
    expect(toolsHead).toContain('min-height: 20px')
    expect(toolsHead).toContain('max-height: 20px')

    expect(style).toMatch(/@media \(pointer: coarse\)/)
    expect(style).toMatch(/\.agent-thought-summary \{ height: 32px; min-height: 32px; max-height: 32px;/)
    expect(chat).toMatch(/@media \(pointer: coarse\)[\s\S]*\.chat-thought-summary \{ height: 20px; min-height: 20px; max-height: 20px;/)
    expect(tools).toMatch(/@media \(pointer: coarse\)[\s\S]*\.agent-tools-head \{ height: 20px; min-height: 20px; max-height: 20px;/)

    expect(style).not.toMatch(/@media \(max-width:\s*767px\)[^{]*\{[^}]*\.agent-thought-summary/)
    expect(chat).not.toMatch(/@media \(max-width:\s*767px\)[^{]*\{[^}]*\.chat-thought-summary/)
    expect(tools).not.toMatch(/@media \(max-width:\s*767px\)[^{]*\{[^}]*\.agent-tools-head/)

    expect(style).toContain('.agent-thought { margin: 0 0 2px;')
    expect(chat).toContain('.chat-thought { margin: 0 0 2px; }')
    expect(tools).toContain('margin: 0 0 2px;')

    const elapsed = block(style, '\\.agent-elapsed')
    expect(elapsed).toContain('min-height: 24px')
    expect(elapsed).toContain('font-size: 14px')
    expect(elapsed).toContain('line-height: 1')
    expect(elapsed).toContain('letter-spacing: 0.01em')
    expect(elapsed).toContain('color: rgb(var(--c-txt2))')
    expect(elapsed).not.toContain('13.5px')
    expect(elapsed).not.toContain('--c-txt3')

    expect(block(style, '\\.agent-elapsed-chevron')).toContain('color: rgb(var(--c-txt2))')
    expect(style).toMatch(/\.agent-elapsed:hover\s*\{[^}]*color:\s*rgb\(var\(--c-txt\)\)/)
    expect(style).toMatch(/\.agent-elapsed:hover \.agent-elapsed-chevron\s*\{[^}]*color:\s*rgb\(var\(--c-txt\)\)/)
    expect(style).toMatch(/\[aria-expanded='true'\] \.agent-elapsed-chevron\s*\{[^}]*transform:\s*rotate\(90deg\)/)

    const rule = block(style, '\\.agent-elapsed-rule')
    expect(rule).toContain('height: 1px')
    expect(rule).toContain('margin: 4px 0 8px')
    expect(rule).toContain('background: rgb(var(--c-line))')
  })

  it('renders agent thought as 13.5px / 1.6 and chat thought as 12.5px / 1.45, both with an 8px gap', () => {
    const agentBody = block(style, '\\.agent-thought-body')
    expect(agentBody).toContain('font-size: 13.5px')
    expect(agentBody).toContain('line-height: 1.6')
    expect(style).toMatch(/\.agent-thought-body p\s*\{[^}]*margin:\s*0 0 8px/)
    for (const [css, selector] of [
      [chat, '\\.chat-thought-body'],
    ] as const) {
      const body = block(css, selector)
      expect(body).toContain('font-size: 12.5px')
      expect(body).toContain('line-height: 1.45')
      expect(body).not.toContain('line-height: 1.8')
      expect(body).not.toContain('line-height: 1.75')
      expect(body).not.toContain('whitespace-pre-wrap')
      expect(css).toMatch(new RegExp(`${selector} p\\s*\\{[^}]*margin:\\s*0 0 8px`))
    }
    expect(timeline).not.toMatch(/agent-thought-body whitespace-pre-wrap/)
    expect(timeline).toContain('thoughtParagraphs(')
  })

  it('uses the Codex prose rhythm and leaves other blocks alone', () => {
    const prose = block(chat, '\\.chat-prose\\.md,\\s*\\.chat-thread \\.chat-prose,\\s*\\.chat-prose \\.md')
    expect(prose).toContain('font-size: 15px')
    expect(prose).toContain('line-height: 23px')
    expect(prose).not.toContain('line-height: 1.65')
    expect(prose).toContain('color: rgb(var(--c-txt))')
    expect(prose).not.toContain('1.85')

    expect(chat).toMatch(/\.chat-thread \.chat-prose p\s*\{\s*margin:\s*0 0 11px;\s*\}/)
    expect(chat).toMatch(/\.chat-thread \.chat-prose :is\(p, ul, ol, h1, h2, h3, h4, pre, blockquote\):first-child\s*\{\s*margin-top:\s*0;\s*\}/)
    expect(chat).toMatch(/\.chat-thread \.chat-prose :is\(p, ul, ol, pre, blockquote\):last-child\s*\{\s*margin-bottom:\s*0;\s*\}/)

    const lists = block(chat, '\\.chat-thread \\.chat-prose :is\\(ul, ol\\)')
    expect(lists).toContain('margin: 10px 0')
    expect(lists).toContain('padding-left: 1.5em')
    expect(chat).toMatch(/\.chat-thread \.chat-prose li \+ li\s*\{\s*margin-top:\s*8px;\s*\}/)
    expect(chat).not.toMatch(/\.chat-thread \.chat-prose p\s*\{[^}]*4px/)
    expect(chat).not.toMatch(/:lang\(zh(?:-CN)?\)/)

    const user = block(chat, '\\.chat-thread \\.chat-user-message')
    expect(user).toContain('font-size: 15px')
    expect(user).toContain('line-height: 1.75')
    expect(block(chat, '\\.chat-thread \\.chat-prose :is\\(h1, h2, h3, h4\\)')).toContain('margin-block: 1.35em .5em')
    expect(block(chat, '\\.chat-thread \\.chat-prose pre')).toContain('margin-block: 1em')
    expect(block(chat, '\\.chat-thread \\.chat-prose pre')).toContain('line-height: 1.75')
    expect(block(chat, '\\.chat-thread \\.chat-prose blockquote')).toContain('margin-block: 1em')
    expect(block(chat, '\\.chat-thread \\.chat-prose table')).toContain('margin-block: 1em')
    expect(block(chat, '\\.chat-thread \\.chat-prose hr')).toContain('margin-block: 1.5em')
  })

  it('keeps the mobile composer hint from inheriting an inflated 16px row', () => {
    expect(chat).toMatch(/@media \(max-width:\s*767px\)[\s\S]*?\.chat-composer \.chat-input\s*\{\s*line-height:\s*1\.5;/)
  })

  it('uses a 2px block gap and lines the thought summary up with the tool row', () => {
    expect(timeline).not.toContain('mb-3')
    expect(timeline).toContain('agent-live-message')
    expect(style).toContain('.agent-live-message { margin: 0 0 2px;')
    expect(style).toContain('.agent-live-message:last-child { margin-bottom: 0; }')

    expect(style).toContain('.agent-elapsed-note { margin-bottom: 2px; }')
    expect(style).not.toContain('margin-bottom: 8px;')
    expect(style).not.toContain('margin-bottom: 4px;')

    const detail = block(tools, '\\.agent-tool-detail')
    expect(detail).toContain('margin: 2px 0 2px 28px')
    expect(detail).not.toContain('10px')
    expect(tools).toMatch(/\.agent-tools:has\(> \.agent-tool-list > li > \.agent-tool-line\)\s*\{\s*margin-bottom:\s*0;\s*\}/)
    expect(tools).toMatch(/\.agent-tool-list:has\(> li:last-child > \.agent-tool-detail\)\s*\{\s*padding-bottom:\s*0;\s*\}/)

    expect(style).toContain('.agent-thought-summary::marker { content: none; }')
    expect(style).toContain('.agent-thought-summary::-webkit-details-marker { display: none; }')

    expect(chat).toMatch(/\.agent-timeline :is\(\.agent-live-message, \.agent-elapsed-note\)/)
    expect(chat).toMatch(/\.agent-timeline \.agent-live-message \.stream-md-block:last-child/)
    expect(chat).toMatch(/:is\(p, ul, ol, h1, h2, h3, h4, pre, blockquote, table, hr\):not\(:has/)
    expect(chat).toMatch(/:not\(:is\(p, ul, ol, h1, h2, h3, h4, pre, blockquote, table, hr\) ~ \*\)/)
    expect(chat).toMatch(/\.stream-md-block:not\(:last-child\) > p \{\s*margin-bottom: 11px;\s*\}/)
    expect(chat).toMatch(/\.chat-thread \.chat-prose p\s*\{\s*margin:\s*0 0 11px;\s*\}/)
  })
})

const chromiumReady = existsSync(chromium.executablePath())

describe('rendered timeline gaps', () => {
  // This case launches Chromium before it can measure the rendered layout.
  it.skipIf(!chromiumReady)('measures the open output against the next status row', { timeout: 30_000 }, async () => {
    const browser = await chromium.launch()
    try {
      const page = await browser.newPage()
      await page.setContent(`<!doctype html><style>
        ${tools}
        .md p { margin: 8px 0; }
        .stream-md, .stream-md-block { display: contents; }
        .timeline { display: flex; flex-direction: column; width: 420px; }
        .agent-thought { margin: 0 0 2px; }
        .agent-thought-summary, .agent-tools-head { display: flex; height: 20px; align-items: center; }
        .agent-live-message { margin: 0 0 2px; }
        ${chat}
      </style>
      <div class="timeline" id="open">
        <div class="agent-tools">
          <button class="agent-tools-head">使用了 1 个工具</button>
          <ul class="agent-tool-list">
            <li>
              <div class="agent-tool-line">shell</div>
              <div class="agent-tool-detail"><div><pre class="agent-tool-code" id="output">exit 1</pre></div></div>
            </li>
          </ul>
        </div>
        <details class="agent-thought"><summary class="agent-thought-summary" id="after-output">思考过程</summary></details>
      </div>
      <div class="timeline" id="folded">
        <div class="agent-tools"><button class="agent-tools-head" id="folded-head">使用了 1 个工具</button></div>
        <details class="agent-thought"><summary class="agent-thought-summary" id="after-folded">思考过程</summary></details>
      </div>
      <div class="timeline" id="listed">
        <div class="agent-tools">
          <button class="agent-tools-head">使用了 1 个工具</button>
          <ul class="agent-tool-list"><li><div class="agent-tool-line" id="line">读取文件</div></li></ul>
        </div>
        <details class="agent-thought"><summary class="agent-thought-summary" id="after-line">思考过程</summary></details>
      </div>
      <div class="timeline agent-timeline" id="conversation">
        <div class="agent-tools"><button class="agent-tools-head" id="conversation-head">使用了 1 个工具</button></div>
        <div class="chat-prose md agent-live-message"><span>
          <p id="conversation-a">第一段</p>
          <p id="conversation-b">第二段</p>
        </span></div>
      </div>
      <div class="chat-thread"><div class="timeline agent-timeline" id="stream">
        <div class="chat-prose md agent-live-message"><span class="stream-md">
          <span class="stream-md-block"><p id="stream-a">第一段</p></span>
          <span class="stream-md-block"><p id="stream-b">第二段</p></span>
        </span></div>
        <div class="chat-prose md agent-live-message" id="table-message"><span class="stream-md">
          <span class="stream-md-block"><table id="stream-table"><tr><td>1</td></tr></table></span>
        </span></div>
      </div></div>`)
      const gap = await page.evaluate(() => {
        const boxGap = (a: Element, b: Element) =>
          Math.round((b.getBoundingClientRect().top - a.getBoundingClientRect().bottom) * 100) / 100
        const byId = (id: string) => document.getElementById(id)!
        const tableMessage = byId('table-message')
        const table = byId('stream-table')
        return {
          outputToNext: boxGap(byId('output'), byId('after-output')),
          detailToNext: boxGap(document.querySelector('.agent-tool-detail')!, byId('after-output')),
          foldedToNext: boxGap(byId('folded-head'), byId('after-folded')),
          listToNext: boxGap(byId('line'), byId('after-line')),
          conversationToProse: boxGap(byId('conversation-head'), byId('conversation-a')),
          conversationParagraphs: boxGap(byId('conversation-a'), byId('conversation-b')),
          streamParagraphs: boxGap(byId('stream-a'), byId('stream-b')),
          tableSlack: Math.round((tableMessage.getBoundingClientRect().bottom - table.getBoundingClientRect().bottom) * 100) / 100,
        }
      })
      expect(gap.outputToNext).toBe(2)
      expect(gap.detailToNext).toBe(2)
      expect(gap.foldedToNext).toBe(2)
      expect(gap.listToNext).toBe(2)
      expect(gap.conversationToProse).toBe(2)
      expect(gap.conversationParagraphs).toBe(8)
      expect(gap.streamParagraphs).toBe(11)
      expect(gap.tableSlack).toBe(0)
    } finally {
      await browser.close()
    }
  })
})
