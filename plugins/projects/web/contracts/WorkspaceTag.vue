<script setup lang="ts">
import Icon from '@/components/ui/Icon.vue'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { inspected } from './workspaceChoice'

const props = defineProps<{ row: Conversation; location: 'tree' | 'heading' | 'list' }>()
const route = useRoute()
const { active } = useConversations()
const anchor = ref<HTMLSpanElement>()
const panel = ref<HTMLElement>()
const { t } = useI18n()
const id = computed(() => 'ws-' + props.location + '-' + props.row.id)
const related = computed(() => !!props.row.spaceId && inspected.value?.spaceId === props.row.spaceId)
const open = computed(() => related.value && inspected.value?.anchor === anchor.value)
const count = computed(() => active.value.filter((chat) => chat.spaceId === props.row.spaceId).length)
const position = ref<Record<string, string>>({})
let touchDelay: number | undefined
function place() {
  if (!anchor.value || !panel.value) return
  const r = anchor.value.getBoundingClientRect()
  const box = panel.value.getBoundingClientRect()
  const gap = 8,
    vw = window.innerWidth,
    vh = window.innerHeight
  const clamp = (v: number, limit: number) => Math.max(gap, Math.min(v, limit - gap))
  let x = r.left,
    y = r.bottom + gap
  const group = anchor.value.closest('.space-chats, [data-testid=workspace-conversations]')
  const drawer = anchor.value.closest('[data-testid="mobile-nav-drawer"]')
  if (props.location === 'tree' && !drawer && vw - r.right > box.width + 2 * gap) {
    x = r.right + gap
    y = r.top + (r.height - box.height) / 2
  } else {
    if (props.location === 'tree') x = r.right - box.width
    if (props.location === 'list' && group) {
      const list = group.getBoundingClientRect()
      x = Math.max(list.left, Math.min(r.left, list.right - box.width))
    }
    if (y + box.height + gap > vh && r.top > vh - r.bottom) y = r.top - box.height - gap
    if (group) {
      // Keep all matching sessions visible when a side placement is unavailable.
      const rows = [...group.querySelectorAll<HTMLElement>('.ws-tag.is-linked')].map((el) => el.getBoundingClientRect())
      const top = Math.min(r.top, ...rows.map((b) => b.top))
      const bottom = Math.max(r.bottom, ...rows.map((b) => b.bottom))
      const room = box.height + gap * 2
      if (top >= room && top > vh - bottom) y = top - gap - box.height
      else if (vh - bottom >= room) y = bottom + gap
      else if (top >= room) y = top - gap - box.height
    }
  }
  position.value = {
    left: Math.round(clamp(x, vw - box.width)) + 'px',
    top: Math.round(clamp(y, vh - box.height)) + 'px',
  }
}
function close() {
  window.clearTimeout(touchDelay)
  if (inspected.value?.anchor === anchor.value) inspected.value = null
}
function show() {
  if (!anchor.value || !props.row.spaceId || open.value) return
  position.value = { visibility: 'hidden' }
  inspected.value = { spaceId: props.row.spaceId, anchor: anchor.value }
  nextTick(place)
}
// A touch screen has no hover. Brief taps do nothing and lifting the finger dismisses the preview.
function press(event: PointerEvent) {
  if (event.pointerType !== 'touch' || !event.isPrimary) return
  window.clearTimeout(touchDelay)
  touchDelay = window.setTimeout(show, 350)
}
function escape(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    event.stopPropagation()
    close()
  }
}
watch(open, (visible, _, cleanup) => {
  if (!visible) return
  window.addEventListener('keydown', escape, true)
  window.addEventListener('resize', close)
  window.addEventListener('scroll', close, true)
  window.addEventListener('blur', close)
  cleanup(() => {
    window.removeEventListener('keydown', escape, true)
    window.removeEventListener('resize', close)
    window.removeEventListener('scroll', close, true)
    window.removeEventListener('blur', close)
  })
})
watch([() => route.fullPath, () => props.row.id], close)
onBeforeUnmount(close)
</script>

<template>
  <span
    ref="anchor"
    role="img"
    tabindex="0"
    class="ws-tag"
    :class="['ws-' + location, { 'is-linked': related }]"
    :data-testid="id"
    :aria-label="t('projects.isolation.heading')"
    :aria-describedby="open ? id + '-info' : undefined"
    @pointerenter="$event.pointerType !== 'touch' && show()"
    @pointerleave="close"
    @pointerdown.prevent="press"
    @pointerup="$event.pointerType === 'touch' && close()"
    @pointercancel="close"
    @focus="anchor?.matches(':focus-visible') && show()"
    @blur="close"
  >
    <span class="ws-chip">
      <Icon name="workspace-isolated" :size="14" :interactive="false" />
      <span class="ws-short">{{ t('projects.isolation.badge') }}</span>
    </span>
  </span>
  <Teleport v-if="open" to="body">
    <aside
      :id="id + '-info'"
      ref="panel"
      role="tooltip"
      class="ws-pop"
      data-testid="workspace-detail"
      :style="position"
    >
      <div class="ws-pop-title">
        <Icon name="workspace-isolated" :size="14" :interactive="false" />
        <strong>{{ t('projects.isolation.heading') }}</strong>
      </div>
      <dl>
        <dt>{{ t('projects.isolation.chats') }}</dt>
        <dd>{{ t(count > 1 ? 'projects.isolation.shared' : 'projects.isolation.count', { n: count }) }}</dd>
      </dl>
    </aside>
  </Teleport>
</template>

<style>
/* Shared workspace details and the sidebar and toolbar labels. */
.ws-tag,
.ws-pop {
  --ws-ink: light-dark(#7051b5, #c7adff);
  --ws-wash: light-dark(#f2edfc, #382d50);
}
.ws-tag {
  flex: none;
  min-width: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font: inherit;
  padding: 0;
  border: 0;
  background: none;
  color: var(--ws-ink);
  border-radius: 7px;
  cursor: default;
  vertical-align: middle;
  white-space: nowrap;
  touch-action: manipulation;
  user-select: none;
  -webkit-user-select: none;
  -webkit-touch-callout: none;
  -webkit-tap-highlight-color: transparent;
}
.ws-tag:focus-visible {
  outline: 2px solid var(--ws-ink);
  outline-offset: -1px;
}
.ws-tree {
  order: 2;
  align-self: stretch;
  min-width: 28px;
  min-height: 30px;
  padding-inline: 2px;
  margin-inline: 4px 2px;
}
.ws-chip {
  min-width: 0;
  display: inline-flex;
  gap: 3px;
  align-items: center;
  justify-content: center;
  padding: 1px 6px;
  border-radius: 5px;
  background: var(--ws-wash);
  font-family: inherit;
  font-size: 11px;
  font-weight: 500;
  line-height: 17px;
  transition:
    background-color 0.15s,
    box-shadow 0.15s;
}
.ws-chip svg {
  height: 12px;
  width: 12px;
  flex: none;
}
.ws-tag.is-linked .ws-chip {
  background: color-mix(in srgb, var(--ws-wash) 89%, var(--ws-ink));
}
.ws-tag[aria-describedby] .ws-chip {
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--ws-ink) 35%, transparent);
}
.task-stack .project .chat-row:has(.ws-tag.is-linked) .chat-title {
  color: rgb(var(--c-txt));
}
.ws-heading {
  min-height: 30px;
  max-width: 46%;
}
.ws-heading .ws-chip {
  gap: 5px;
  border-radius: 6px;
  font-size: 12px;
  line-height: 18px;
  padding: 2px 7px;
}
.ws-heading svg {
  width: 13px;
  height: 13px;
}
/* Keep the role and chevron in the same columns, with workspace information next to the title. */
[data-testid='workspace-conversations'] {
  container: continue-list / inline-size;
}
.ws-continue.existing-chat {
  position: relative;
  min-width: 0;
  isolation: isolate;
}
.ws-continue.existing-chat .ws-open-chat {
  display: flex;
  align-items: center;
  min-width: 0;
  gap: 10px;
  position: static;
  z-index: auto;
}
.ws-continue .ws-open-chat::after {
  content: '';
  position: absolute;
  inset: 0;
  z-index: 2;
  border-radius: inherit;
}
.ws-continue .ws-open-chat:focus-visible {
  outline: 0;
}
.ws-continue .ws-open-chat:focus-visible::after {
  outline: 2px solid rgb(var(--c-accent) / 0.6);
  outline-offset: -2px;
  border-radius: 10px;
}
.in-workspace .group-block .ws-continue:has(.ws-open-chat:focus-visible) [data-icon='chevron-right'] {
  opacity: 1;
}
.ws-continue .ws-agent {
  flex: none;
  max-width: 28%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.ws-continue .ws-list {
  position: relative;
  z-index: 3;
  min-height: 36px;
  margin-inline: -4px;
  padding: 0 4px;
  color: light-dark(#707785, #a9afbc);
  transition: color 0.16s;
}
.ws-continue .ws-list .ws-chip {
  gap: 4px;
  font-size: 12px;
  line-height: 18px;
  font-weight: 400;
  background: none;
  box-shadow: none;
  padding: 0;
}
.ws-continue .ws-list svg {
  height: 14px;
  width: 14px;
  stroke-width: 1.6;
}
.ws-continue .ws-list:is(.is-linked, :focus-visible) {
  color: var(--ws-ink);
}
@container continue-list (max-width:340px) {
  .ws-continue .ws-list {
    min-width: 36px;
    margin-inline: -8px;
    min-height: 40px;
  }
  .ws-continue .ws-list svg {
    height: 16px;
    width: 16px;
  }
  .ws-continue .ws-list .ws-short {
    display: none;
  }
}
@media (prefers-reduced-motion: reduce) {
  .ws-continue .ws-list {
    transition: none;
  }
}
.ws-pop {
  pointer-events: none;
  position: fixed;
  z-index: 10040;
  width: min(236px, calc(100vw - 16px));
  padding: 13px 15px 14px;
  box-sizing: border-box;
  border-radius: 13px;
  border: 1px solid rgb(var(--c-line) / 0.92);
  background: light-dark(rgb(var(--c-surface)), #222229);
  color: rgb(var(--c-txt));
  box-shadow:
    0 8px 30px rgb(12 22 42 / 0.1),
    0 2px 5px rgb(12 22 42 / 0.045);
  font-size: 13px;
  line-height: 19px;
  font-weight: 400;
}
.ws-pop-title {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-bottom: 10px;
}
.ws-pop-title svg {
  flex: none;
  width: 16px;
  height: 16px;
  color: var(--ws-ink);
}
.ws-pop-title strong {
  font-weight: 600;
  font-size: 14px;
}
.ws-pop dl {
  display: grid;
  grid-template-columns: auto 1fr;
  align-items: baseline;
  gap: 6px 23px;
  margin: 0;
}
.ws-pop dt {
  color: light-dark(#70737d, #a5a7b3);
  font-size: 12px;
}
.ws-pop dd {
  margin: 0;
  font-size: 12px;
}
.ws-pop code {
  font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
  font-size: 12px;
  overflow-wrap: anywhere;
}
.ws-changes {
  font-variant-numeric: tabular-nums;
  display: flex;
  gap: 10px;
  font-weight: 500;
}
.ws-changes :first-child {
  color: light-dark(#148269, #6bd7b0);
}
.ws-changes :last-child {
  color: light-dark(#bf4346, #ff979a);
}
@media (pointer: coarse) {
  .ws-tree {
    order: 0;
    min-width: 38px;
    margin-right: 0;
  }
  .ws-chip {
    font-size: 12px;
    padding: 2px 7px;
  }
}
@container chat-pane (max-width:560px) {
  .conversation-pane .conversation-heading:has(.ws-heading) {
    gap: 6px;
  }
  .ws-heading {
    min-height: 32px;
  }
  .ws-heading .ws-chip {
    font-size: 11px;
    padding: 1px 5px;
    gap: 3px;
  }
  .ws-heading svg {
    width: 12px;
    height: 12px;
  }
}
@media (max-width: 370px) {
  .conversation-pane .conversation-heading:has(.ws-heading) + .ml-auto {
    gap: 2px;
  }
  .ws-heading .ws-chip svg {
    display: none;
  }
  .ws-heading .ws-chip {
    padding-inline: 4px;
  }
  .ws-heading {
    max-width: none;
  }
}
@media (prefers-reduced-motion: reduce) {
  .ws-chip {
    transition: none;
  }
}
/* A matching badge does not imply a matching worktree. */
:is(.chat-row, .ws-continue):has(.ws-tag.is-linked) {
  --link-accent: light-dark(#9163dd, #c2adff);
}
.task-stack .project .chat-row:has(.ws-tag.is-linked)::after,
.ws-continue:has(.ws-tag.is-linked) {
  background: color-mix(in srgb, var(--link-accent) 10%, transparent);
}
.ws-continue.is-hover-ink:has(.ws-tag.is-linked) {
  background: color-mix(in srgb, var(--link-accent) 4%, transparent);
}
.task-stack .project .chat-row:has(.ws-tag.is-linked).selected::after {
  background: color-mix(in srgb, var(--link-accent) 13%, var(--sidebar-active-bg));
}
html[lang='en'] .ws-pop {
  width: min(258px, calc(100vw - 16px));
}
html[lang='en'] .ws-pop-title strong {
  font-size: 13px;
}
@media (hover: hover) and (pointer: fine) {
  .task-stack .project .chat-row:has(.ws-tag:hover) .options:not(:focus-within) {
    opacity: 0;
    pointer-events: none;
  }
}
</style>
