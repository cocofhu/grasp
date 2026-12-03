<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, onMounted, ref, watch, type CSSProperties } from 'vue'
import Icon from '@/components/ui/Icon.vue'
import { referenceIcon, referenceTone } from '@/lib/solo/referenceDisplay'
import { applyEdit } from '@/lib/solo/referenceTokens'
import type { ReferenceComposer } from '@/lib/solo/useReferenceComposer'

/**
 * Draws each reference's `@label` span as a chip exactly where it sits in the
 * slotted textarea. A mirror with the textarea's text metrics renders the
 * text on top while the textarea's own glyphs go transparent, so typing, the
 * caret, selection, IME and undo all stay native.
 */
const props = defineProps<{
  composer: ReferenceComposer
  testId: string
}>()

const MIRRORED = [
  'fontFamily', 'fontSize', 'fontWeight', 'fontStyle', 'fontStretch', 'fontVariant', 'fontFeatureSettings', 'fontKerning',
  'lineHeight', 'letterSpacing', 'wordSpacing', 'textIndent', 'textTransform', 'textAlign', 'direction', 'tabSize',
  'whiteSpace', 'wordBreak', 'overflowWrap', 'paddingTop', 'paddingRight', 'paddingBottom', 'paddingLeft', 'color', 'opacity',
] as const

const host = ref<HTMLElement | null>(null)
const live = ref('')
const box = ref<CSSProperties>({})
const scroll = ref(0)
let field: HTMLTextAreaElement | null = null
let observer: ResizeObserver | null = null

/** Tokens over the text the textarea shows now; mid-IME it runs ahead of the model. */
const shown = computed(() => {
  const model = props.composer.text.value
  const tokens = props.composer.tokens.value
  return live.value === model ? tokens : applyEdit(tokens, model, live.value)
})
const active = computed(() => shown.value.length > 0)

function measure() {
  const el = field
  if (!el || !host.value) return
  el.classList.toggle('composer-ref-field', active.value)
  if (!active.value) return
  const cs = getComputedStyle(el)
  const style: Record<string, string> = {}
  for (const key of MIRRORED) style[key] = cs[key]
  const at = el.getBoundingClientRect()
  const base = host.value.getBoundingClientRect()
  box.value = {
    ...style,
    top: `${at.top - base.top + el.clientTop}px`,
    left: `${at.left - base.left + el.clientLeft}px`,
    width: `${el.clientWidth}px`,
    height: `${el.clientHeight}px`,
  }
  scroll.value = el.scrollTop
}

function sync() {
  if (!field) return
  live.value = field.value
  void nextTick(measure)
}

function onScroll() {
  scroll.value = field?.scrollTop ?? 0
}

function onSelection() {
  if (field && document.activeElement === field) props.composer.snapSelection()
}

const onCopy = (e: ClipboardEvent) => props.composer.onCopy(e)
const onCut = (e: ClipboardEvent) => props.composer.onCut(e)

watch([() => props.composer.text.value, () => props.composer.tokens.value], () => void nextTick(sync), { flush: 'post' })
watch(active, () => void nextTick(measure))

onMounted(() => {
  field = host.value?.querySelector('textarea') ?? null
  if (!field) return
  field.addEventListener('input', sync)
  field.addEventListener('scroll', onScroll, { passive: true })
  field.addEventListener('copy', onCopy)
  field.addEventListener('cut', onCut)
  field.addEventListener('mouseup', onSelection)
  document.addEventListener('selectionchange', onSelection)
  observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(() => measure())
  observer?.observe(field)
  sync()
})
onBeforeUnmount(() => {
  observer?.disconnect()
  document.removeEventListener('selectionchange', onSelection)
  if (!field) return
  field.removeEventListener('input', sync)
  field.removeEventListener('scroll', onScroll)
  field.removeEventListener('copy', onCopy)
  field.removeEventListener('cut', onCut)
  field.removeEventListener('mouseup', onSelection)
  field.classList.remove('composer-ref-field')
})

/** The textarea's text with token spans as chips; a trailing newline still gets its line. */
function MirrorText() {
  const text = live.value
  const out: (string | ReturnType<typeof h>)[] = []
  let at = 0
  for (const token of shown.value) {
    if (token.start > at) out.push(text.slice(at, token.start))
    const span = text.slice(token.start, token.end)
    out.push(h('span', { class: ['composer-ref', `composer-ref--${token.ref.kind}`], 'data-testid': 'solo-reference-chip' }, [
      h('span', { class: 'composer-ref__at' }, [
        h('span', { class: ['composer-ref__icon', referenceTone(token.ref)] }, [h(Icon, { name: referenceIcon(token.ref), size: 12, interactive: false })]),
        h('span', { class: 'composer-ref__glyph' }, '@'),
      ]),
      span.slice(1),
    ]))
    at = token.end
  }
  out.push(text.slice(at), '\u200b')
  return out
}
</script>

<template>
  <div ref="host" class="relative min-w-0">
    <slot />
    <div v-if="active" :data-testid="testId" class="composer-ref-mirror" :style="box" aria-hidden="true">
      <div class="composer-ref-mirror__text" :style="{ transform: `translateY(${-scroll}px)` }"><MirrorText /></div>
    </div>
  </div>
</template>

<style>
/* The mirror draws the text; the textarea keeps the caret (currentColor) and selection. */
.composer-ref-field {
  -webkit-text-fill-color: transparent;
}
/* ::selection ignores the fill color; only `color` hides selected glyphs. Any ::selection rule drops the default highlight. */
.composer-ref-field::selection {
  background-color: Highlight;
  color: transparent;
  -webkit-text-fill-color: transparent;
}
.composer-ref-mirror {
  position: absolute;
  z-index: 1;
  box-sizing: border-box;
  overflow: hidden;
  pointer-events: none;
}
.composer-ref-mirror__text {
  min-height: 100%;
}
/* Pill drawn around the glyphs without changing their width, so the mirror stays aligned. */
.composer-ref {
  border-radius: var(--radius-5);
  background: rgb(var(--c-accent) / 0.12);
  box-shadow: 0 0 0 2px rgb(var(--c-accent) / 0.12);
  -webkit-box-decoration-break: clone;
  box-decoration-break: clone;
}
.composer-ref--solo {
  background: rgb(var(--c-ok) / 0.12);
  box-shadow: 0 0 0 2px rgb(var(--c-ok) / 0.12);
}
html:not(.light) .composer-ref {
  background: rgb(var(--c-accent) / 0.22);
  box-shadow: 0 0 0 2px rgb(var(--c-accent) / 0.22);
}
html:not(.light) .composer-ref--solo {
  background: rgb(var(--c-ok) / 0.16);
  box-shadow: 0 0 0 2px rgb(var(--c-ok) / 0.16);
}
/* The icon takes the @'s place; the @ stays (invisible) so widths match the textarea. */
.composer-ref__at {
  position: relative;
}
.composer-ref__glyph {
  color: transparent;
}
.composer-ref__icon {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
}
.composer-ref__icon:not([class*='ref-tone--']) {
  color: rgb(var(--c-txt2));
}
</style>
