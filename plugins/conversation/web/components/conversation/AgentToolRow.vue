<script setup lang="ts">
/**
 * One tool call as a sentence with its glyph: "已读取 SettingsView.vue",
 * "已在代码中搜索 “foo”", or the command itself. Built-in calls with a target
 * read in the past tense once done; Grasp and unknown tools keep their label
 * and summary. A call with input/output toggles its detail below the line.
 */
import { computed, toRef } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ToolRow } from './agentToolRows'
import Icon from '@/components/ui/Icon.vue'
import { useStepIconMotion } from './useStepIconMotion'

const props = withDefaults(defineProps<{
  row: ToolRow
  open: boolean
  detailId: string
  /** The turn is streaming: a row that lands now plays its glyph once. */
  live?: boolean
}>(), { live: false })
const emit = defineEmits<{ toggle: []; openArtifact: [name: string]; openPreview: [] }>()

const { t, te } = useI18n()

/** i18n key of the sentence, or '' when the call reads as label + summary. */
const phrase = computed(() => {
  const r = props.row
  if (r.labelKey === 'ls' && !r.target && r.summary && r.state !== 'failed') {
    return `pages.clarify.toolSentence.${r.state === 'running' ? 'running' : 'done'}.lsHere`
  }
  if (!r.target || !r.labelKey || r.labelKey.startsWith('grasp.')) return ''
  if (r.labelKey === 'shell') return r.state === 'failed' ? 'pages.clarify.toolSentence.failed.shell' : ''
  if (r.state === 'failed') return ''
  const key = `pages.clarify.toolSentence.${r.state === 'running' ? 'running' : 'done'}.${r.labelKey}`
  return te(key) ? key : ''
})
const bareCommand = computed(() => props.row.labelKey === 'shell' && !!props.row.target && props.row.state !== 'failed')
const glyph = computed(() => (props.row.state === 'failed' ? 'alert' : props.row.icon))
const motionKey = useStepIconMotion(glyph, toRef(() => props.row.state), computed(() => props.row.state === 'running'), toRef(() => props.live))
const stateLabel = computed(() => (props.row.state === 'running' ? t('pages.clarify.toolRunning') : t('pages.clarify.toolFailed')))
</script>

<template>
  <li data-testid="agent-tool-row" :data-state="row.state">
    <div class="agent-tool-line">
      <component
        :is="row.details ? 'button' : 'div'"
        :type="row.details ? 'button' : undefined"
        class="agent-tool-row-main"
        :aria-expanded="row.details ? open : undefined"
        :aria-controls="open ? detailId : undefined"
        :data-testid="row.details ? 'agent-tool-row-toggle' : undefined"
        data-icon-motion-host
        @click="row.details && emit('toggle')"
      >
        <Icon
          :name="glyph"
          :size="16"
          :motion-key="motionKey"
          class="agent-tool-icon"
          :class="{ 'agent-tool-running': row.state === 'running', 'agent-tool-failed': row.state === 'failed' }"
          aria-hidden="true"
          data-testid="agent-tool-icon"
          :data-state="row.state"
        />
        <i18n-t
          v-if="phrase"
          :keypath="phrase"
          tag="span"
          scope="global"
          class="agent-tool-label agent-tool-sentence"
          :title="row.title"
          data-testid="agent-tool-label"
        >
          <template #target><span class="agent-tool-target" :title="row.summary" data-testid="agent-tool-summary">{{ row.target }}</span></template>
        </i18n-t>
        <span v-else-if="bareCommand" class="agent-tool-label agent-tool-sentence" :title="row.title" data-testid="agent-tool-label"
          ><span class="agent-tool-target" :title="row.summary" data-testid="agent-tool-summary">{{ row.target }}</span></span
        >
        <template v-else>
          <span
            class="agent-tool-label"
            :class="{ 'agent-tool-label--summary': !!row.summary }"
            :title="row.title"
            data-testid="agent-tool-label"
            >{{ row.label }}</span
          >
          <span v-if="row.summary" class="agent-tool-summary agent-tool-target" :title="row.summary" data-testid="agent-tool-summary">{{ row.summary }}</span>
        </template>
        <span
          v-if="row.duration"
          class="agent-tool-duration tabular-nums"
          :title="t('pages.clarify.toolDuration', { d: row.duration })"
          data-testid="agent-tool-duration"
          >{{ row.duration }}</span
        >
        <span
          v-if="row.state !== 'done' && !(phrase && row.state === 'running')"
          class="agent-tool-state"
          :class="row.state === 'running' ? 'agent-tool-running' : 'agent-tool-failed'"
          >{{ stateLabel }}</span
        >
        <Icon :interactive="false"
          v-if="row.details"
          name="chevron-right"
          :size="12"
          class="agent-tool-chevron"
          :class="{ 'rotate-90': open }"
          aria-hidden="true"
        />
      </component>
      <button
        v-if="row.artifact"
        type="button"
        class="agent-tool-action"
        :title="row.artifact"
        data-testid="agent-tool-open-artifact"
        @click="emit('openArtifact', row.artifact)"
      >
        {{ t('pages.clarify.toolOpenArtifact') }}
      </button>
      <button
        v-else-if="row.preview"
        type="button"
        class="agent-tool-action"
        data-testid="agent-tool-open-preview"
        @click="emit('openPreview')"
      >
        {{ t('pages.clarify.toolOpenPreview') }}
      </button>
    </div>
    <div v-if="open" :id="detailId" class="agent-tool-detail" data-testid="agent-tool-detail">
      <div v-if="row.label !== row.title && !(row.labelKey && !row.labelKey.startsWith('grasp.'))" class="agent-tool-raw-name">
        {{ t('pages.clarify.toolRawName') }} <span class="font-mono" data-testid="agent-tool-raw-name">{{ row.title }}</span>
      </div>
      <div v-if="row.input">
        <div class="agent-tool-detail-label">{{ t('pages.clarify.toolInput') }}</div>
        <pre class="agent-tool-code font-mono" data-testid="agent-tool-input">{{ row.input }}</pre>
      </div>
      <div v-if="row.output">
        <div class="agent-tool-detail-label" :class="{ 'agent-tool-failed': row.state === 'failed' }">{{ t('pages.clarify.toolOutput') }}</div>
        <pre class="agent-tool-code font-mono" :class="{ 'agent-tool-code--failed': row.state === 'failed' }" data-testid="agent-tool-output">{{ row.output }}</pre>
      </div>
    </div>
  </li>
</template>

<style scoped src="./agentToolGroup.css"></style>
