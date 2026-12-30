<script setup lang="ts" generic="K extends StudioTab">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import { isManagedRegionKey } from '@/plugins/api/shared/regionPolicy'
import { tabIcons, type StudioTab } from '../../lib/agent/agentStudioTabs'
import type { AgentStudioDraft } from '../../lib/agent/agentStudioDraft'

const props = defineProps<{
  tabs: readonly K[]
  modelValue: K
  draft: AgentStudioDraft
  touch: boolean
}>()
const emit = defineEmits<{ 'update:modelValue': [key: K] }>()
const { t } = useI18n()
const counts = computed<Partial<Record<StudioTab, number>>>(() => ({
  mcp: props.draft.mcp.length,
  env: props.draft.env.filter(e => !isManagedRegionKey(e.k)).length,
}))
const strip = ref<HTMLElement>()
const track = ref<HTMLElement>()
const fadeLeft = ref(false)
const fadeRight = ref(false)
let observer: ResizeObserver | undefined

function updateEdges() {
  const el = strip.value
  if (!el) return
  fadeLeft.value = el.scrollLeft > 4
  fadeRight.value = el.scrollLeft + el.clientWidth < el.scrollWidth - 4
}

function revealActive() {
  const el = strip.value
  const active = track.value?.querySelector<HTMLElement>('[aria-selected="true"]')
  if (!el || !active) return
  if (el.scrollWidth > el.clientWidth) {
    const bounds = el.getBoundingClientRect()
    const item = active.getBoundingClientRect()
    if (item.left < bounds.left + 24 || item.right > bounds.right - 24) {
      el.scrollLeft += (item.left + item.right - bounds.left - bounds.right) / 2
    }
  }
  updateEdges()
}

function scrollTabs(direction: number) {
  const el = strip.value
  if (!el) return
  // Keep some overlap between pages, but expose the last tab fully when it fits.
  const remaining = direction > 0 ? el.scrollWidth - el.clientWidth - el.scrollLeft : el.scrollLeft
  const step = remaining <= el.clientWidth ? remaining : Math.max(1, el.clientWidth - 64)
  el.scrollLeft += direction * step
}

function navigate(event: KeyboardEvent, index: number) {
  const length = props.tabs.length
  const positions: Record<string, number> = {
    ArrowRight: (index + 1) % length, ArrowLeft: (index + length - 1) % length,
    Home: 0, End: length - 1,
  }
  const next = positions[event.key]
  if (next === undefined) return
  event.preventDefault()
  track.value?.querySelectorAll('button')[next]?.focus({ preventScroll: true })
  emit('update:modelValue', props.tabs[next]!)
}

watch(() => props.modelValue, revealActive, { flush: 'post' })
onMounted(() => {
  if (typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(revealActive)
    observer.observe(strip.value!)
    observer.observe(track.value!)
  }
  revealActive()
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <div class="relative min-w-0 flex-1">
    <div ref="strip" data-test="studio-tab-strip" class="overflow-x-auto [scrollbar-width:none]" @scroll="updateEdges">
      <div ref="track" role="tablist" class="flex w-max items-center gap-1 sm:gap-3">
        <button
          v-for="(key, i) in tabs" :key="key" type="button" role="tab"
          :aria-selected="modelValue === key" :tabindex="modelValue === key ? 0 : -1"
          :data-studio-tab="key"
          class="group relative inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap px-2.5 text-[13px] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent/60"
          :class="[touch ? 'min-h-11' : 'h-11', modelValue === key ? 'font-semibold text-accent-2' : 'font-medium text-txt2 hover:text-txt']"
          @click="emit('update:modelValue', key)" @keydown="navigate($event, i)"
        >
          <Icon v-if="!touch" :name="tabIcons[key]" :size="16" :interactive="false" />
          <span>{{ t('pages.agentStudio.tabs.' + key) }}</span>
          <span
            v-if="counts[key]" class="min-w-[18px] rounded-md px-1 text-center text-[11px] leading-[18px] tabular-nums"
            :class="modelValue === key ? 'bg-accent-dim text-accent-2' : 'bg-elevated text-txt3'"
          >{{ counts[key] }}</span>
          <span
            class="pointer-events-none absolute inset-x-1.5 bottom-0 h-0.5 rounded-full transition-colors"
            :class="modelValue === key ? 'bg-accent' : 'group-hover:bg-line-strong'" aria-hidden="true"
          />
        </button>
      </div>
    </div>
    <div v-if="fadeLeft" data-test="tab-fade-left" class="pointer-events-none absolute inset-y-0 left-0 flex bg-gradient-to-r from-surface" :class="touch ? 'w-6' : 'w-10 from-50%'">
      <button
        v-if="!touch" type="button" class="pointer-events-auto grid w-6 place-items-center text-txt2 hover:text-accent-2"
        :aria-label="t('pages.agentStudio.scrollLeft')" @click="scrollTabs(-1)"
      ><Icon name="chevron-left" :size="16" /></button>
    </div>
    <div v-if="fadeRight" data-test="tab-fade-right" class="pointer-events-none absolute inset-y-0 right-0 flex justify-end bg-gradient-to-l from-surface" :class="touch ? 'w-6' : 'w-10 from-50%'">
      <button
        v-if="!touch" type="button" class="pointer-events-auto grid w-6 place-items-center text-txt2 hover:text-accent-2"
        :aria-label="t('pages.agentStudio.scrollRight')" @click="scrollTabs(1)"
      ><Icon name="chevron-right" :size="16" /></button>
    </div>
  </div>
</template>
