import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

export function langForPath(p: string): string {
  const ext = p.split('.').pop()?.toLowerCase() || ''
  return ({ md: 'markdown', markdown: 'markdown', json: 'json', sh: 'shell', bash: 'shell', zsh: 'shell', js: 'javascript', mjs: 'javascript', ts: 'typescript', py: 'python', yml: 'yaml', yaml: 'yaml', toml: 'ini', txt: 'plaintext' } as Record<string, string>)[ext] || 'plaintext'
}

export function isMdPath(p: string): boolean {
  return p.toLowerCase().endsWith('.md')
}

type TreeNode = { name: string; path: string; dir: boolean; children: Map<string, TreeNode> }
export type TreeRow = { name: string; path: string; dir: boolean; depth: number }

export function fileTree(paths: string[]) {
  const root: TreeNode = { name: '', path: '', dir: true, children: new Map() }
  for (const path of paths) {
    const segs = path.split('/').filter(Boolean)
    let cur = root
    let acc = ''
    segs.forEach((seg, i) => {
      acc = acc ? `${acc}/${seg}` : seg
      const leaf = i === segs.length - 1
      let child = cur.children.get(seg)
      if (!child) {
        child = { name: seg, path: acc, dir: !leaf, children: new Map() }
        cur.children.set(seg, child)
      }
      cur = child
    })
  }
  return root
}

export function treeRows(tree: TreeNode, expanded: (path: string) => boolean) {
  const out: TreeRow[] = []
  const walk = (node: TreeNode, depth: number) => {
    const kids = Array.from(node.children.values()).sort((a, b) =>
      a.dir === b.dir ? a.name.localeCompare(b.name) : a.dir ? -1 : 1,
    )
    for (const k of kids) {
      out.push({ name: k.name, path: k.path, dir: k.dir, depth })
      if (k.dir && expanded(k.path)) walk(k, depth + 1)
    }
  }
  walk(tree, 0)
  return out
}

// Account for space occupied by settings navigation and surrounding dialogs.
export function useFilePanelSize(isMobile: () => boolean) {
  const panelEl = ref<HTMLElement | null>(null)
  const panelWidth = ref(0)
  const compactFiles = computed(() => isMobile() || (panelWidth.value > 0 && panelWidth.value < 640))
  let resizeObserver: ResizeObserver | undefined
  function measurePanel() {
    const width = panelEl.value?.getBoundingClientRect().width ?? 0
    if (width > 0) panelWidth.value = width
  }
  onMounted(() => {
    measurePanel()
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(measurePanel)
      if (panelEl.value) resizeObserver.observe(panelEl.value)
    }
    window.addEventListener('resize', measurePanel)
  })
  onBeforeUnmount(() => {
    resizeObserver?.disconnect()
    window.removeEventListener('resize', measurePanel)
  })
  return { panelEl, compactFiles }
}
