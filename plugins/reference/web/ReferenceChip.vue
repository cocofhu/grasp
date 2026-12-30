<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { artifactFilePreview, referenceHref, referenceIcon, referenceTone, referenceLabel, referenceRevision, startReferenceDrag, type MessageReference } from './lib/reference-ui'

const props = defineProps<{
  reference: MessageReference
  defaultRepo?: string
  removable?: boolean
  /** History chips open their target; composer chips do not. */
  link?: boolean
  sharedChatLinksOnly?: boolean
}>()
const emit = defineEmits<{ (e: 'remove'): void }>()
const { t, te } = useI18n()

const ArtifactFilePreview = artifactFilePreview()
const label = computed(() => referenceLabel(props.reference, props.defaultRepo))
const icon = computed(() => referenceIcon(props.reference))
const tone = computed(() => referenceTone(props.reference))
const invalidPin = computed(() => props.reference.kind === 'artifact' && referenceRevision(props.reference) === null)
const warn = computed(() => props.reference.access === 'denied' || !!props.reference.error || invalidPin.value)
// Matches message.ProjectIDPrefix. A shared chat can be absent from the paged sidebar.
const privateChat = computed(() => props.sharedChatLinksOnly && props.reference.kind === 'conversation'
  && !props.reference.target.startsWith('conversation-team-'))
const href = computed(() => {
  if (!props.link || privateChat.value || (props.reference.kind === 'artifact' && warn.value)) return ''
  return referenceHref(props.reference)
})
const external = computed(() => props.reference.kind !== 'conversation')
const previewOpen = ref(false)
// A reused chip must never switch an open preview to a different file or revision.
watch(href, () => { previewOpen.value = false })

function previewArtifact(event: MouseEvent) {
  if (event.defaultPrevented || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
  event.preventDefault()
  previewOpen.value = true
}
/** Only the attributes the chosen element needs: an explicit undefined href would override RouterLink's. */
const linkAttrs = computed(() => {
  if (!href.value) return {}
  if (!external.value) return { to: href.value }
  if (props.reference.kind === 'artifact') return { href: href.value, 'aria-haspopup': 'dialog', onClick: previewArtifact }
  return { href: href.value, target: '_blank', rel: 'noopener noreferrer' }
})
/** New references store a denial code; older ones stored the message itself. */
function deniedReason(error?: string): string {
  const key = `pages.conversation.reference.deniedReasons.${error}`
  return error && te(key) ? t(key) : error || ''
}
const tip = computed(() => {
  const r = props.reference
  if (r.error === 'deleted') return t(r.kind === 'artifact' ? 'pages.conversation.reference.artifactDeleted' : 'pages.conversation.reference.deleted')
  if (r.access === 'denied') return t('pages.conversation.reference.denied', { reason: deniedReason(r.error) })
  if (invalidPin.value) return t('errors.reference_revision_invalid', { revision: String(r.anchor ?? r.revision) })
  if (r.access === 'unchecked') return t('pages.conversation.reference.unchecked')
  const parts = [r.title || label.value]
  if (r.kind === 'conversation' && typeof r.messages === 'number') parts.push(t('pages.conversation.reference.pinned', { n: r.messages }))
  if (privateChat.value) parts.push(t('pages.conversation.reference.privateChat'))
  if (r.kind === 'artifact' && (r.anchor || r.revision)) parts.push(t('pages.conversation.reference.artifactRevision', { n: r.anchor || r.revision }))
  return parts.join(' · ')
})
/** Sent chips can be dragged into a composer again, keeping a pinned artifact revision. */
const dragRef = computed(() => props.removable || warn.value ? null : props.reference)
function onDragStart(e: DragEvent) {
  if (dragRef.value) startReferenceDrag(e, dragRef.value)
}
</script>

<template>
  <component
    :is="!href ? 'span' : external ? 'a' : RouterLink"
    v-bind="linkAttrs"
    class="ref-chip"
    :class="[`ref-chip--${reference.kind}`, { 'ref-chip--warn': warn }]"
    :title="tip"
    :draggable="dragRef ? 'true' : undefined"
    data-testid="conversation-reference-chip"
    @dragstart="onDragStart"
  >
    <span class="ref-chip__icon" :class="tone" :data-icon="icon"><Icon :name="icon" :size="12" :interactive="false" /></span>
    <span class="truncate">{{ label }}</span>
    <button
      v-if="removable"
      type="button"
      class="ref-chip__x"
      :aria-label="t('pages.conversation.reference.remove', { label })"
      @mousedown.prevent
      @click.stop.prevent="emit('remove')"
    ><Icon name="close" :size="10" /></button>
    <AppModal v-if="previewOpen && href" open :width="960" close-on-esc trap-focus @close="previewOpen = false">
      <template #header>
        <span class="min-w-0 truncate text-[15px] font-semibold text-txt" :title="label">{{ label }}</span>
      </template>
      <ArtifactFilePreview v-if="ArtifactFilePreview" :file="{ artifactId: reference.target, revision: Number(reference.anchor), name: label }" />
    </AppModal>
  </component>
</template>

<style scoped>
.ref-chip {
  display: inline-flex;
  max-width: 260px;
  height: 22px;
  align-items: center;
  gap: 4px;
  border-radius: 6px;
  background: rgb(var(--c-accent) / 0.12);
  padding: 0 7px;
  color: rgb(var(--c-txt));
  font-size: 12px;
  vertical-align: middle;
}
a.ref-chip:hover,
.ref-chip[href]:hover {
  background: rgb(var(--c-accent) / 0.2);
}
.ref-chip--conversation {
  background: rgb(var(--c-ok) / 0.12);
}
.ref-chip--warn {
  background: rgb(var(--c-err) / 0.1);
  color: rgb(var(--c-txt2));
}
.ref-chip__icon {
  display: grid;
  flex: none;
  place-items: center;
}
/* Parents list chips in <TransitionGroup name="ref-chip">. */
.ref-chip-enter-active {
  transition: opacity 220ms cubic-bezier(0.16, 1, 0.3, 1), transform 220ms cubic-bezier(0.16, 1, 0.3, 1);
}
.ref-chip-leave-active {
  pointer-events: none;
  transition: opacity 140ms ease, transform 140ms ease;
}
.ref-chip-enter-from,
.ref-chip-leave-to {
  opacity: 0;
  transform: scale(0.86);
}
.ref-chip-move {
  transition: transform 200ms cubic-bezier(0.16, 1, 0.3, 1);
}
.ref-chip {
  transform-origin: left center;
}
@media (prefers-reduced-motion: reduce) {
  .ref-chip-enter-active,
  .ref-chip-leave-active,
  .ref-chip-move {
    transition: none;
  }
}
.ref-chip__x {
  display: grid;
  width: 14px;
  height: 14px;
  margin-right: -3px;
  place-items: center;
  border-radius: 4px;
  color: rgb(var(--c-txt3));
  transition: background 150ms ease, color 150ms ease;
}
.ref-chip__x:hover {
  background: rgb(var(--c-txt) / 0.08);
  color: rgb(var(--c-txt));
}
</style>

<style>
/* Dark surfaces swallow the 12% tint: lift the fill, add a hairline, and brighten merged purple. */
html:not(.light) .ref-chip {
  background: rgb(var(--c-accent) / 0.2);
  box-shadow: inset 0 0 0 1px rgb(var(--c-accent) / 0.28);
}
html:not(.light) a.ref-chip:hover,
html:not(.light) .ref-chip[href]:hover {
  background: rgb(var(--c-accent) / 0.28);
}
html:not(.light) .ref-chip--conversation {
  background: rgb(var(--c-ok) / 0.14);
  box-shadow: inset 0 0 0 1px rgb(var(--c-ok) / 0.26);
}
html:not(.light) .ref-chip--warn {
  background: rgb(var(--c-err) / 0.14);
  box-shadow: inset 0 0 0 1px rgb(var(--c-err) / 0.3);
}
html:not(.light) .ref-chip__icon.ref-tone--merged {
  color: rgb(var(--c-accent-hover));
}
</style>
