import { afterEach, describe, expect, it, vi } from 'vitest'

vi.mock('dompurify', () => ({
  default: {
    sanitize: (html: string) => html,
  },
}))

import {
  clearMarkdownCache,
  getMarkdownParseCount,
  markdownCacheSize,
  renderChatMarkdown,
  renderChatMarkdownBlocks,
  renderMarkdown,
  renderMarkdownBlocks,
  resetMarkdownParseCount,
  type MarkdownBlockCache,
} from './markdown'

afterEach(() => {
  clearMarkdownCache()
  resetMarkdownParseCount()
})

describe('renderMarkdown cache', () => {
  it('parses once for identical source and returns the same HTML', () => {
    const src = '# Hello\n\n**world**'
    const a = renderMarkdown(src)
    expect(getMarkdownParseCount()).toBe(1)
    expect(a).toContain('<strong>world</strong>')

    const b = renderMarkdown(src)
    expect(getMarkdownParseCount()).toBe(1)
    expect(b).toBe(a)
    expect(markdownCacheSize()).toBe(1)
  })

  it('parses again when source text changes', () => {
    renderMarkdown('one')
    renderMarkdown('two')
    expect(getMarkdownParseCount()).toBe(2)
    expect(markdownCacheSize()).toBe(2)
  })

  it('evicts oldest entries beyond LRU capacity', () => {
    for (let i = 0; i < 70; i++) {
      renderMarkdown(`doc-${i}`)
    }
    expect(markdownCacheSize()).toBe(64)
    // Oldest should be gone → re-parse
    const before = getMarkdownParseCount()
    renderMarkdown('doc-0')
    expect(getMarkdownParseCount()).toBe(before + 1)
  })
})

describe('renderMarkdownBlocks', () => {
  it('renders one HTML string per top-level block', () => {
    const cache = new Map<string, string>()
    const blocks = renderMarkdownBlocks('# Title\n\npara **one**\n\n- a\n- b\n\n```ts\nconst x = 1\n```', cache)
    expect(blocks).toHaveLength(4)
    expect(blocks[0]).toContain('<h1')
    expect(blocks[1]).toContain('<strong>one</strong>')
    expect(blocks[2]).toContain('<li>a</li>')
    expect(blocks[3]).toContain('language-ts')
  })

  it('re-parses only the block still being written', () => {
    const cache = new Map<string, string>()
    const first = renderMarkdownBlocks('# Title\n\npara', cache)
    resetMarkdownParseCount()
    const next = renderMarkdownBlocks('# Title\n\npara grows', cache)
    expect(getMarkdownParseCount()).toBe(1)
    expect(next[0]).toBe(first[0])
    expect(next[1]).toContain('para grows')
  })

  it('resolves reference links across blocks and drops empty ones', () => {
    const cache = new Map<string, string>()
    const blocks = renderMarkdownBlocks('see [docs][d]\n\n[d]: https://example.com', cache)
    expect(blocks).toHaveLength(1)
    expect(blocks[0]).toContain('href="https://example.com"')
  })

  it('prunes stale entries once the cache outgrows the live set', () => {
    const cache = new Map<string, string>()
    for (let i = 0; i < 80; i++) renderMarkdownBlocks(`p${i}`, cache)
    expect(cache.size).toBeLessThanOrEqual(65)
    expect(renderMarkdownBlocks('', cache)).toEqual([])
  })
})

describe('renderChatMarkdown', () => {
  const src = '说明如下：<script>关键步骤</script>\n\n**加粗**\n\n```js\nconst x = 1\n```'

  it('escapes raw HTML but still renders emphasis and code', () => {
    const html = renderChatMarkdown(src)
    expect(html).toContain('关键步骤')
    expect(html).toContain('&lt;script&gt;')
    expect(html).not.toContain('<script')
    expect(html).toContain('<strong>加粗</strong>')
    expect(html).toContain('<span class="hljs-keyword">const</span>')
    expect(html).toContain('language-js')
  })

  it('does not change artifact markdown, which still receives raw HTML', () => {
    const plain = renderMarkdown('hi <script>x</script>')
    expect(plain).toContain('<script>')
    const chat = renderChatMarkdown('hi <script>x</script>')
    expect(chat).not.toContain('<script')
    expect(chat).toContain('x')
  })

  it('treats ATX headings with or without a space after the hashes', () => {
    expect(renderChatMarkdown('## 上游交接')).toMatch(/<h2[^>]*>上游交接<\/h2>/)
    expect(renderChatMarkdown('##上游交接')).toMatch(/<h2[^>]*>上游交接<\/h2>/)
  })

  it('defers inline images in both saved and streaming chat messages', () => {
    const text = '![frame](/shot.png "Page")'
    for (const html of [renderChatMarkdown(text), ...renderChatMarkdownBlocks(text, new Map())]) {
      expect(html).toContain('loading="lazy"')
      expect(html).toContain('decoding="async"')
      expect(html).toContain('src="/shot.png" alt="frame" title="Page"')
    }
    expect(renderMarkdown(text)).not.toContain('loading="lazy"')
  })

  it('opens chat links in a new window', () => {
    const html = renderChatMarkdown('见 [#1087](https://github.com/acme/web/pull/1087) 和 http://127.0.0.1:5173/')
    expect(html).toContain('<a target="_blank" rel="noopener noreferrer" href="https://github.com/acme/web/pull/1087">#1087</a>')
    expect(html).toContain('<a target="_blank" rel="noopener noreferrer" href="http://127.0.0.1:5173/">')
    expect(renderMarkdown('[x](https://example.com)')).not.toContain('target=')
  })

  it('only starts a tight heading at a line start', () => {
    const mention = renderChatMarkdown('@#815 @#814 这两个看看')
    expect(mention).not.toContain('<h')
    expect(mention).toContain('@#815 @#814 这两个看看')
    expect(renderChatMarkdown('正文\n#标题')).toMatch(/<p>正文<\/p>\s*<h1[^>]*>标题<\/h1>/)
  })

  it('keeps issue references at a line start as text', () => {
    const html = renderChatMarkdown('#1304 上次的 web-e2e 被取消\n\n#1307\nOwner')
    expect(html).not.toContain('<h')
    expect(html).toContain('#1304 上次的 web-e2e 被取消')
    expect(html).toContain('#1307')
  })

  it('keeps fenced code characters that look like tags', () => {
    const html = renderChatMarkdown('```html\n<script>alert(1)</script>\n```')
    expect(html).toContain('language-html')
    expect(html).toContain('&lt;<span class="hljs-name">script</span>&gt;')
    expect(html).toContain('>alert</span>(<span class="hljs-number">1</span>)')
    expect(html).toContain('&lt;/<span class="hljs-name">script</span>&gt;')
    expect(html).not.toContain('<script')
  })

  it('renders the same blocks while a reply streams', () => {
    const cache = new Map<string, string>()
    const blocks = renderChatMarkdownBlocks(src, cache)
    expect(blocks.join('')).toContain('关键步骤')
    expect(blocks.join('')).toContain('<strong>加粗</strong>')
    expect(blocks.join('')).toContain('<span class="hljs-keyword">const</span>')
    expect(blocks.join('')).not.toContain('<script')
  })
})

describe('Markdown code blocks', () => {
  it('highlights Go using the language tag in full and streaming Markdown', () => {
    const src = '```Go title\nfunc sum(x int) int {\n\treturn x + 1\n}\n```'
    const renders = [
      renderMarkdown(src),
      renderChatMarkdown(src),
      ...renderMarkdownBlocks(src, new Map()),
      ...renderChatMarkdownBlocks(src, new Map()),
    ]
    for (const html of renders) {
      expect(html).toContain('class="language-go"')
      expect(html).toContain('<span class="hljs-keyword">func</span>')
      expect(html).toContain('<button type="button" class="md-code-copy"')
    }
  })

  it.each(['', 'unknown'])('makes plain code copyable for the %j language tag', (language) => {
    const html = renderChatMarkdown(`\`\`\`${language}\n  <tag> & text\n\`\`\``)
    expect(html).toContain('  &lt;tag&gt; &amp; text</code>')
    expect(html).toContain('<button type="button" class="md-code-copy"')
  })
})

const SCREENSHOT_URL = 'http://127.0.0.1:18080/conversation/s-running'
const SCREENSHOT_SENTENCE =
  `${SCREENSHOT_URL}（中文）。这是模拟会话，不是真实后端。交付时不要把会话环境入口加回更多菜单、错误卡或空态。`

function anchors(html: string): { href: string; text: string }[] {
  return [...html.matchAll(/<a (?:target="_blank" rel="noopener noreferrer" )?href="([^"]*)">([^<]*)<\/a>/g)].map((match) => ({
    href: match[1].replace(/&amp;/g, '&'),
    text: match[2].replace(/&amp;/g, '&'),
  }))
}

describe('bare URL boundary', () => {
  const renders = [renderChatMarkdown, renderMarkdown]

  it('keeps the screenshot sentence link on the URL for every renderer', () => {
    const htmls = [
      renderChatMarkdown(SCREENSHOT_SENTENCE),
      renderMarkdown(SCREENSHOT_SENTENCE),
      renderChatMarkdownBlocks(SCREENSHOT_SENTENCE, new Map()).join(''),
      renderMarkdownBlocks(SCREENSHOT_SENTENCE, new Map()).join(''),
    ]
    for (const html of htmls) {
      expect(anchors(html)).toEqual([{ href: SCREENSHOT_URL, text: SCREENSHOT_URL }])
      expect(html).toContain(`${SCREENSHOT_URL}</a>（中文）。这是模拟会话`)
      expect(html).not.toContain('s-running（')
    }
  })

  it('leaves a newline before the URL outside the anchor', () => {
    const src = `桌面浏览器停在\n${SCREENSHOT_SENTENCE}`
    for (const render of renders) {
      const html = render(src)
      expect(html).toContain('停在<br>')
      expect(anchors(html)).toEqual([{ href: SCREENSHOT_URL, text: SCREENSHOT_URL }])
      expect(html).toContain(`${SCREENSHOT_URL}</a>（中文）`)
    }
  })

  it('stops before fullwidth punctuation', () => {
    for (const punct of ['。', '，', '、', '；', '：', '（', '）', '！', '？']) {
      for (const render of renders) {
        const html = render(`https://example.com/a${punct}尾`)
        expect(anchors(html)).toEqual([{ href: 'https://example.com/a', text: 'https://example.com/a' }])
        expect(html).toContain(`</a>${punct}尾`)
      }
    }
  })

  it('keeps a query string and leaves the following Chinese comma outside', () => {
    const url = 'https://example.com/a?q=1&x=2'
    for (const render of renders) {
      const html = render(`${url}，然后继续`)
      expect(anchors(html)).toEqual([{ href: url, text: url }])
      expect(html).toContain('</a>，然后继续')
    }
  })

  it('keeps balanced parentheses, percent-encoding, and IPv6 inside the link', () => {
    const wiki = 'https://en.wikipedia.org/wiki/URL_(disambiguation)'
    const encoded = 'https://example.com/%E4%B8%AD'
    const ipv6 = 'http://[::1]:8080/conversation'
    for (const render of renders) {
      expect(anchors(render(`${wiki}（说明）`))).toEqual([{ href: wiki, text: wiki }])
      expect(anchors(render(`${encoded}文`))).toEqual([{ href: encoded, text: encoded }])
      const ipv6Html = render(`${ipv6}（中文）`)
      const [link] = anchors(ipv6Html)
      expect(link.text).toBe(ipv6)
      expect(decodeURI(link.href)).toBe(ipv6)
      expect(ipv6Html).toContain('</a>（中文）')
    }
  })

  it('drops trailing ASCII punctuation but not a balanced closing paren', () => {
    for (const punct of ['.', ',', '!', '?', ')']) {
      for (const render of renders) {
        const html = render(`https://example.com/path${punct}`)
        expect(anchors(html)).toEqual([
          { href: 'https://example.com/path', text: 'https://example.com/path' },
        ])
        expect(html).toContain(`</a>${punct}`)
      }
    }
    const wiki = 'https://en.wikipedia.org/wiki/URL_(disambiguation)'
    expect(anchors(renderChatMarkdown(`${wiki}.`))).toEqual([{ href: wiki, text: wiki }])
    expect(renderChatMarkdown(`${wiki}.`)).toContain('</a>.')
  })

  it('links each bare URL on its own', () => {
    const first = 'http://a.example/one'
    const second = 'https://b.example/two'
    for (const render of renders) {
      expect(anchors(render(`${first} ${second}`))).toEqual([
        { href: first, text: first },
        { href: second, text: second },
      ])
      expect(anchors(render(`${first}和${second}`))).toEqual([
        { href: first, text: first },
        { href: second, text: second },
      ])
    }
  })

  it('leaves explicit links, code, and spaced Chinese alone', () => {
    for (const render of renders) {
      expect(anchors(render('[中文说明](https://example.com)'))).toEqual([
        { href: 'https://example.com', text: '中文说明' },
      ])
      expect(anchors(render('http://example.com/a 然后'))).toEqual([
        { href: 'http://example.com/a', text: 'http://example.com/a' },
      ])
      const inline = render('`http://127.0.0.1:18080/conversation/s-running（中文）`')
      const fenced = render('```\nhttp://127.0.0.1:18080/conversation/s-running（中文）。\n```')
      expect(inline).not.toContain('<a ')
      expect(inline).toContain('s-running（中文）')
      expect(fenced).not.toContain('<a ')
      expect(fenced).toContain('s-running（中文）')
    }
  })

  it('still links www. and ftp without adopting host:port or a bare scheme', () => {
    for (const render of renders) {
      expect(anchors(render('www.example.com/docs（说明）'))).toEqual([
        { href: 'http://www.example.com/docs', text: 'www.example.com/docs' },
      ])
      expect(anchors(render('ftp://files.example.com/a（中文）'))).toEqual([
        { href: 'ftp://files.example.com/a', text: 'ftp://files.example.com/a' },
      ])
      expect(anchors(render('写给 user@example.com。'))).toEqual([
        { href: 'mailto:user@example.com', text: 'user@example.com' },
      ])
      expect(anchors(render('<https://example.com/a>'))).toEqual([
        { href: 'https://example.com/a', text: 'https://example.com/a' },
      ])
      for (const src of ['http://', 'http://（中文）', 'http://.', '127.0.0.1:8080', '0.0.0.0:18080', 'javascript:alert(1)']) {
        expect(render(src)).not.toContain('<a ')
      }
    }
  })
})

describe('CJK emphasis boundary', () => {
  const renders = [
    renderChatMarkdown,
    renderMarkdown,
    (src: string) => renderChatMarkdownBlocks(src, new Map()).join(''),
    (src: string) => renderMarkdownBlocks(src, new Map()).join(''),
  ]

  it('closes bold that ends in fullwidth punctuation before Chinese text', () => {
    for (const render of renders) {
      const html = render('- **复用现有查询：**设备授权流程里本来就有 `fetchUser`')
      expect(html).toContain('<strong>复用现有查询：</strong>设备授权流程')
      expect(html).not.toContain('**')
    }
  })

  it('opens and closes around CJK punctuation on either side', () => {
    const cases: Array<[string, string]> = [
      ['**结论：**可以合并', '<strong>结论：</strong>可以合并'],
      ['**注意（重要）**这里', '<strong>注意（重要）</strong>这里'],
      ['这是**“关键”**步骤', '这是<strong>“关键”</strong>步骤'],
      ['先读**《规范》**再改', '先读<strong>《规范》</strong>再改'],
      ['这是*「强调」*文字', '这是<em>「强调」</em>文字'],
      ['**Note：**继续', '<strong>Note：</strong>继续'],
      ['**读 `x.md`：**然后', '<strong>读 <code>x.md</code>：</strong>然后'],
      ['\u{20000}**“关键”**步骤', '\u{20000}<strong>“关键”</strong>步骤'],
      ['**结论：*重要*：**正文', '<strong>结论：<em>重要</em>：</strong>正文'],
    ]
    for (const render of renders) {
      for (const [src, want] of cases) expect(render(src)).toContain(want)
    }
  })

  it('pairs each relaxed closer with the nearest opener', () => {
    for (const render of renders) {
      expect(render('**结论：**正文**另一个：**后面')).toContain(
        '<strong>结论：</strong>正文<strong>另一个：</strong>后面',
      )
      expect(render('**注意 **结论：**正文')).toContain('**注意 <strong>结论：</strong>正文')
    }
  })

  it('leaves CommonMark emphasis and non-emphasis asterisks unchanged', () => {
    for (const render of renders) {
      expect(render('**结论**：可以')).toContain('<strong>结论</strong>：可以')
      expect(render('a **b.**c')).toContain('**b.**c')
      expect(render('2 * 3 = 6，然后')).not.toMatch(/<em>|<strong>/)
      expect(render('**未闭合：设备')).toContain('**未闭合：设备')
      expect(render('`**结论：**正文`')).toContain('<code>**结论：**正文</code>')
      expect(render('```\n**结论：**正文\n```')).toContain('**结论：**正文')
      expect(render('**结论：\\**正文')).not.toMatch(/<em>|<strong>/)
      expect(render('He said **“hi”**there')).toContain('**“hi”**there')
    }
  })

  it('keeps marked pairing when an earlier opener is unmatched', () => {
    for (const render of renders) {
      expect(render('**未闭合：设备 and later **粗体**')).toContain(
        '**未闭合：设备 and later <strong>粗体</strong>',
      )
      expect(render('注意 **这里 还有 **重点**')).toContain('注意 **这里 还有 <strong>重点</strong>')
    }
  })
})

describe('mermaid fences', () => {
  const renders = [renderMarkdown, renderChatMarkdown]
  const SOURCE = 'flowchart LR\n  UI[凭证页<br/>设备码] --> DF\n  A -->|x & y| B'

  it('marks a closed mermaid fence for drawing and keeps the source escaped', () => {
    for (const render of renders) {
      const html = render(`前文\n\n\`\`\`mermaid\n${SOURCE}\n\`\`\`\n\n后文`)
      expect(html).toContain('<pre class="md-mermaid"><code class="language-mermaid">flowchart LR\n')
      expect(html).toContain('UI[凭证页&lt;br/&gt;设备码] --&gt; DF')
      expect(html).toContain('A --&gt;|x &amp; y| B</code></pre>')
      expect(html).toContain('<p>后文</p>')
    }
  })

  it('accepts tilde fences, an info string after the language and any case', () => {
    expect(renderMarkdown(`~~~Mermaid title\n${SOURCE}\n~~~`)).toContain('class="md-mermaid"')
    expect(renderChatMarkdown(`\`\`\`\`mermaid\n${SOURCE}\n\`\`\`\``)).toContain('class="md-mermaid"')
  })

  it('leaves a fence that is still streaming as plain code', () => {
    for (const render of renders) {
      const html = render(`\`\`\`mermaid\n${SOURCE}`)
      expect(html).not.toContain('md-mermaid')
      expect(html).toContain('<code class="language-mermaid">')
    }
    expect(renderMarkdown(`\`\`\`\`mermaid\n${SOURCE}\n\`\`\``)).not.toContain('md-mermaid')
  })

  it('renders TypeScript fences as code', () => {
    for (const render of renders) {
      const html = render('```ts\nconst a = 1\n```')
      expect(html).toContain('<code class="language-ts">')
      expect(html).not.toContain('md-mermaid')
    }
  })

  it('marks the block once its closing fence arrives in a stream', () => {
    const cache: MarkdownBlockCache = new Map()
    const open = renderChatMarkdownBlocks(`说明\n\n\`\`\`mermaid\n${SOURCE}`, cache)
    expect(open.at(-1)).not.toContain('md-mermaid')
    const closed = renderChatMarkdownBlocks(`说明\n\n\`\`\`mermaid\n${SOURCE}\n\`\`\`\n\n后文`, cache)
    expect(closed).toHaveLength(3)
    expect(closed[1]).toContain('<pre class="md-mermaid">')
    expect(renderMarkdownBlocks(`\`\`\`mermaid\n${SOURCE}\n\`\`\``, new Map())[0]).toContain('md-mermaid')
  })
})
