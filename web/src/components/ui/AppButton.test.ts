// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { mount } from '@vue/test-utils'
import { h } from 'vue'
import { describe, expect, it } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import { vHoverInk } from '@/plugins/api/shared/hoverInkDirective'
import AppButton from './AppButton.vue'

function mountBtn(props: Record<string, unknown> = {}, slot = '保存') {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(AppButton, {
    props,
    slots: { default: slot },
    global: {
      plugins: [i18n],
      stubs: { Icon: true },
      directives: { 'hover-ink': vHoverInk },
    },
  })
}

describe('AppButton', () => {
  it('renders slot text', () => {
    const wrapper = mountBtn({}, '提交')
    expect(wrapper.text()).toBe('提交')
    wrapper.unmount()
  })

  it('drops primary shadow-glow when glow is false and keeps hover ink', () => {
    const wrapper = mountBtn({ variant: 'primary', glow: false }, '进入运行详情')
    const cls = wrapper.classes().join(' ')
    expect(cls).toContain('bg-accent')
    expect(cls).toContain('text-white')
    expect(cls).not.toMatch(/\bshadow-glow\b/)
    expect(wrapper.classes()).toContain('hover-ink-host')
    expect(wrapper.element.style.getPropertyValue('--hover-ink-color')).toContain('--c-accent-hover')
    wrapper.unmount()
  })

  it('applies primary variant classes', () => {
    const wrapper = mountBtn({ variant: 'primary' })
    const cls = wrapper.classes().join(' ')
    expect(cls).toContain('bg-accent')
    expect(cls).toContain('text-white')
    expect(cls).toContain('shadow-glow')
    expect(wrapper.element.style.getPropertyValue('--hover-ink-color')).toContain('--c-accent-hover')
    wrapper.unmount()
  })

  it('loading keeps original label and size, disables pointer and tab submit', () => {
    const idle = mountBtn({ variant: 'primary' }, '保存')
    const loading = mountBtn({ variant: 'primary', loading: true }, '保存')
    expect(loading.text()).toContain('保存')
    expect(loading.text()).not.toContain('提交中')
    expect(loading.attributes('disabled')).toBeDefined()
    expect(loading.attributes('aria-busy')).toBe('true')
    expect(loading.findComponent({ name: 'AppSpinner' }).exists()).toBe(true)
    const idleClass = idle.classes().filter((c) => c.startsWith('px-') || c.startsWith('py-') || c.startsWith('text-')).join(' ')
    const loadingClass = loading.classes().filter((c) => c.startsWith('px-') || c.startsWith('py-') || c.startsWith('text-')).join(' ')
    expect(loadingClass).toBe(idleClass)
    expect(loading.classes()).toContain('rounded-md')
    idle.unmount()
    loading.unmount()
  })

  it('size sm uses h-6 (24px) height token, not padding-driven height', () => {
    const wrapper = mountBtn({ size: 'sm' })
    const cls = wrapper.classes().join(' ')
    expect(cls).toMatch(/\bh-6\b/)
    expect(cls).toMatch(/\bpx-2.5\b/)
    expect(cls).toMatch(/\btext-xs\b/)
    expect(cls).not.toMatch(/\bpy-/)
    wrapper.unmount()
  })

  it('size md uses h-9 (36px) height token, not padding-driven height', () => {
    const wrapper = mountBtn({ size: 'md' })
    const cls = wrapper.classes().join(' ')
    expect(cls).toMatch(/\bh-9\b/)
    expect(cls).toMatch(/\bpx-3.5\b/)
    expect(cls).toMatch(/\btext-sm\b/)
    expect(cls).not.toMatch(/\bpy-/)
    wrapper.unmount()
  })

  it('adds pressable class when idle and skips it when loading/disabled (g2.1)', () => {
    const idle = mountBtn({ variant: 'primary' })
    expect(idle.classes()).toContain('ui-pressable')
    expect(idle.classes().join(' ')).toMatch(/focus-visible:ring-2/)
    idle.unmount()
    const loading = mountBtn({ variant: 'primary', loading: true })
    expect(loading.classes()).not.toContain('ui-pressable')
    loading.unmount()
    const disabled = mountBtn({ disabled: true })
    expect(disabled.classes()).not.toContain('ui-pressable')
    disabled.unmount()
  })

  it('uses hover-ink host instead of hover:bg-* fill (plan g2.2)', () => {
    const idle = mountBtn({ variant: 'primary' })
    expect(idle.classes()).toContain('hover-ink-host')
    expect(idle.classes().join(' ')).not.toMatch(/hover:bg-/)
    expect(idle.element.style.getPropertyValue('--hover-ink-color')).toContain('--c-accent-hover')
    expect(idle.element.style.getPropertyValue('--hover-ink-color')).not.toContain('--c-accent-2')
    expect(idle.find('.hover-ink').exists()).toBe(true)
    idle.unmount()

    const ghost = mountBtn({ variant: 'ghost' })
    expect(ghost.element.style.getPropertyValue('--hover-ink-color')).toBe('')
    expect(ghost.classes().join(' ')).not.toMatch(/hover:bg-/)
    expect(ghost.classes()).toContain('enabled:hover:text-txt')
    expect(ghost.classes()).toContain('text-txt2')
    ghost.unmount()

    const outline = mountBtn({ variant: 'outline' })
    expect(outline.element.style.getPropertyValue('--hover-ink-color')).toContain('--c-elevated')
    outline.unmount()

    const danger = mountBtn({ variant: 'danger' })
    expect(danger.element.style.getPropertyValue('--hover-ink-color')).toContain('--c-err')
    danger.unmount()
  })

  it('paints an enabled primary cover with the theme accent hover and keeps white text', () => {
    const idle = mountBtn({ variant: 'primary', icon: 'arrow-right' }, '下一步')
    expect(idle.classes()).toContain('bg-accent')
    expect(idle.classes()).toContain('text-white')
    expect(idle.classes().join(' ')).not.toMatch(/hover:text-/)
    expect(idle.classes().join(' ')).not.toMatch(/hover:bg-/)
    const ink = idle.element.style.getPropertyValue('--hover-ink-color')
    expect(ink).toBe('rgb(var(--c-accent-hover))')
    expect(ink).not.toContain('--c-elevated')
    expect(ink).not.toMatch(/5424D8|#5424/)
    const icon = idle.findComponent({ name: 'Icon' })
    expect(icon.props('name')).toBe('arrow-right')
    expect(icon.props('size')).toBe(16)
    idle.unmount()
  })

  it('does not let compiled vendor-mark hover paint the button background', async () => {
    const { readFileSync } = await import('node:fs')
    const { dirname, join } = await import('node:path')
    const { fileURLToPath } = await import('node:url')
    const { compileStyle } = await import('@vue/compiler-sfc')

    const source = readFileSync(
      join(dirname(fileURLToPath(import.meta.url)), '../../../../plugins/agent/web/contracts/VendorMark.vue'),
      'utf8',
    )
    const block = source.match(/<style scoped>([\s\S]*?)<\/style>/)
    expect(block).not.toBeNull()
    const scopeId = 'data-v-vendormark'
    const compiled = compileStyle({
      source: block![1],
      filename: 'VendorMark.vue',
      id: scopeId,
      scoped: true,
    })
    expect(compiled.errors).toEqual([])
    const css = compiled.code
    expect(css).toMatch(/button:hover \.vendor-mark\[data-v-vendormark\]/)
    expect(css).toMatch(/button:focus-visible \.vendor-mark\[data-v-vendormark\]/)
    expect(css).not.toMatch(/(?:^|[,{\n\r])button:hover\s*[,{]/)
    expect(css).not.toMatch(/(?:^|[,{\n\r])button:focus-visible\s*[,{]/)
    expect(css).not.toMatch(/(?:^|[,{\n\r])a:hover\s*[,{]/)
    expect(css).not.toMatch(/(?:^|[,{\n\r])\[role="option"\]:hover\s*[,{]/)

    const styleEl = document.createElement('style')
    styleEl.setAttribute('data-testid', 'vendor-mark-compiled')
    styleEl.textContent = css
    document.head.appendChild(styleEl)

    const disabled = mountBtn({ variant: 'primary', disabled: true, icon: 'arrow-right' }, '下一步')
    const ghost = mountBtn({ variant: 'ghost', icon: 'close' }, '取消')
    const mark = document.createElement('span')
    mark.className = 'vendor-mark'
    mark.setAttribute(scopeId, '')
    disabled.element.appendChild(mark)

    const sheet = styleEl.sheet
    expect(sheet).not.toBeNull()
    const probes: string[] = []
    for (const rule of Array.from(sheet!.cssRules)) {
      if (!(rule instanceof CSSStyleRule)) continue
      if (!rule.style.backgroundColor.includes('var(--c-elevated)')) continue
      for (const sel of rule.selectorText.split(',')) {
        const probe = sel.trim().replace(/:(hover|focus-visible)/g, '')
        probes.push(probe)
        expect(disabled.element.matches(probe)).toBe(false)
        expect(ghost.element.matches(probe)).toBe(false)
      }
    }
    expect(probes.length).toBeGreaterThan(0)
    expect(probes.some((probe) => mark.matches(probe))).toBe(true)

    styleEl.remove()
    disabled.unmount()
    ghost.unmount()
  })

  it('does not paint a hover cover on a disabled or loading primary button', async () => {
    const { nextTick } = await import('vue')
    const { vi } = await import('vitest')
    vi.stubGlobal(
      'matchMedia',
      vi.fn((query: string) => ({
        matches: query.includes('hover: hover') && query.includes('pointer: fine'),
        media: query,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
      })),
    )
    const rect = () => ({
      left: 0, top: 0, width: 96, height: 36, right: 96, bottom: 36, x: 0, y: 0, toJSON: () => ({}),
    })
    const enter = (btn: HTMLElement) => {
      Object.defineProperty(btn, 'getBoundingClientRect', { configurable: true, value: rect })
      btn.dispatchEvent(new PointerEvent('pointerenter', { clientX: 12, clientY: 12, pointerType: 'mouse', bubbles: true }))
    }

    const disabled = mountBtn({ variant: 'primary', disabled: true, icon: 'arrow-right' }, '下一步')
    await nextTick()
    enter(disabled.element)
    expect(disabled.attributes('disabled')).toBeDefined()
    expect(disabled.element.style.getPropertyValue('--hover-ink-color')).toBe('')
    expect(disabled.element.classList.contains('is-hover-ink')).toBe(false)
    expect(disabled.classes()).toContain('text-white')
    expect(disabled.classes()).toContain('disabled:opacity-50')
    disabled.unmount()

    const ghost = mountBtn({ variant: 'ghost', icon: 'close' }, '取消')
    await nextTick()
    enter(ghost.element)
    expect(ghost.element.classList.contains('is-hover-ink')).toBe(false)
    expect(ghost.element.style.getPropertyValue('--hover-ink-color')).toBe('')
    expect(ghost.findComponent({ name: 'Icon' }).props()).toMatchObject({ name: 'close', size: 16 })
    ghost.unmount()

    const live = mountBtn({ variant: 'primary' }, '下一步')
    await nextTick()
    enter(live.element)
    expect(live.element.classList.contains('is-hover-ink')).toBe(true)
    expect(live.element.style.getPropertyValue('--hover-ink-color')).toContain('--c-accent-hover')
    await live.setProps({ disabled: true })
    expect(live.element.classList.contains('is-hover-ink')).toBe(false)
    expect(live.element.classList.contains('is-ink-suppressed')).toBe(true)
    expect(live.element.style.getPropertyValue('--ink-d')).toBe('0px')
    expect(live.element.style.getPropertyValue('--hover-ink-color')).toBe('')
    expect(live.classes()).toContain('text-white')
    enter(live.element)
    expect(live.element.classList.contains('is-hover-ink')).toBe(false)
    live.unmount()

    const loading = mountBtn({ variant: 'primary' }, '下一步')
    await nextTick()
    enter(loading.element)
    expect(loading.element.classList.contains('is-hover-ink')).toBe(true)
    await loading.setProps({ loading: true })
    expect(loading.attributes('aria-busy')).toBe('true')
    expect(loading.element.classList.contains('is-hover-ink')).toBe(false)
    expect(loading.element.classList.contains('is-ink-suppressed')).toBe(true)
    expect(loading.element.style.getPropertyValue('--hover-ink-color')).toBe('')
    loading.unmount()

    vi.unstubAllGlobals()
  })

  it('defines --c-accent-hover for both dark and light themes (plan g1.1)', async () => {
    const { readFileSync } = await import('node:fs')
    const { dirname, join } = await import('node:path')
    const { fileURLToPath } = await import('node:url')
    const css = readFileSync(
      join(dirname(fileURLToPath(import.meta.url)), '../../styles/global.css'),
      'utf8',
    )
    expect(css).toMatch(/--c-accent-hover:\s*167 139 250/)
    expect(css).toMatch(/--c-accent-hover:\s*84 36 216/)
  })

  it('subtle skips hover-ink fill (review v2 / plan g2.2)', () => {
    const subtle = mountBtn({ variant: 'subtle' }, 'Subtle')
    // Directive still mounts host, but binding.enabled is false so no fill color / expand.
    expect(subtle.classes().join(' ')).not.toMatch(/hover:bg-/)
    expect(subtle.element.style.getPropertyValue('--hover-ink-color')).toBe('')
    subtle.unmount()
  })

  it('keeps bare text slot above ink stacking (plan g1.2 / review v1)', () => {
    const idle = mountBtn({ variant: 'primary' }, 'Primary')
    const face = idle.find('span.relative')
    expect(face.exists()).toBe(true)
    expect(face.text()).toBe('Primary')
    expect(face.classes()).toContain('relative')
    expect(face.classes()).toContain('z-[1]')
    const ink = idle.find('.hover-ink')
    expect(ink.exists()).toBe(true)
    idle.unmount()
  })

  it('flows slot inline icons in one centered row so they cannot wrap (plan g1.2)', () => {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const wrapper = mount(AppButton, {
      props: { variant: 'primary', icon: 'plus' },
      slots: {
        default: () => [
          h('span', { 'data-slot-label': '' }, '新建会话'),
          h('svg', { 'data-slot-icon': '' }),
        ],
      },
      global: {
        plugins: [i18n],
        stubs: { Icon: true },
        directives: { 'hover-ink': vHoverInk },
      },
    })
    const face = wrapper.find('span.relative')
    expect(face.classes()).toContain('relative')
    expect(face.classes()).toContain('z-[1]')
    expect(face.classes()).toContain('inline-flex')
    expect(face.classes()).toContain('items-center')
    expect(face.classes()).toContain('gap-1.5')
    expect(face.find('[data-slot-label]').exists()).toBe(true)
    expect(face.find('[data-slot-icon]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('does not enable hover-ink when disabled or loading (plan g1.3 / g2.3)', () => {
    const loading = mountBtn({ loading: true })
    expect(loading.attributes('aria-busy')).toBe('true')
    expect(loading.attributes('disabled')).toBeDefined()
    loading.unmount()
    const disabled = mountBtn({ disabled: true })
    expect(disabled.attributes('disabled')).toBeDefined()
    disabled.unmount()
  })

  it('does not shift content after left-edge hover-ink (plan g2.2)', async () => {
    const { readFileSync } = await import('node:fs')
    const { dirname, join } = await import('node:path')
    const { fileURLToPath } = await import('node:url')
    const { nextTick } = await import('vue')
    const { vi } = await import('vitest')
    const css = readFileSync(
      join(dirname(fileURLToPath(import.meta.url)), '../../styles/global.css'),
      'utf8',
    )
    expect(css).toMatch(/\.hover-ink-host\s*\{[^}]*overflow:\s*clip/s)
    // plan g1.1: transform centering, not negative-margin layout box
    expect(css).not.toMatch(/margin:\s*calc\(\s*var\(--ink-d/)
    expect(css).toMatch(/translate\(-50%,\s*-50%\)/)

    vi.stubGlobal(
      'matchMedia',
      vi.fn((query: string) => ({
        matches: query.includes('hover: hover') && query.includes('pointer: fine'),
        media: query,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
      })),
    )

    const wrapper = mountBtn({ variant: 'primary' }, '保存')
    await nextTick()
    const btn = wrapper.element as HTMLElement
    Object.defineProperty(btn, 'getBoundingClientRect', {
      configurable: true,
      value: () => ({
        left: 20,
        top: 20,
        width: 96,
        height: 36,
        right: 116,
        bottom: 56,
        x: 20,
        y: 20,
        toJSON: () => ({}),
      }),
    })
    const face = wrapper.find('span.relative').element as HTMLElement
    Object.defineProperty(face, 'getBoundingClientRect', {
      configurable: true,
      value: () => ({
        left: 36,
        top: 28,
        width: 32,
        height: 20,
        right: 68,
        bottom: 48,
        x: 36,
        y: 28,
        toJSON: () => ({}),
      }),
    })
    const before = face.getBoundingClientRect().left
    btn.dispatchEvent(
      new PointerEvent('pointerenter', { clientX: 22, clientY: 38, pointerType: 'mouse', bubbles: true }),
    )
    expect(btn.classList.contains('is-hover-ink')).toBe(true)
    expect(btn.scrollLeft).toBe(0)
    expect(face.getBoundingClientRect().left).toBe(before)

    wrapper.unmount()
    vi.unstubAllGlobals()
  })
})
