<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import AppSwitchRow from '@/components/ui/AppSwitchRow.vue'
import { getFeatures } from '@/plugins/api/features'
import type { components } from '@/plugins/api/schemas'
import { req } from '@/plugins/api/transport/httpCore'
import ProjectIcon, { projectColor } from '../contracts/ProjectIcon.vue'
import { useProjects } from '../contracts/useProjects'

type Operation = components['schemas']['ProjectLifecycleView']
type Input = components['schemas']['ProjectLifecycleRequest']
const { id, action, pending } = defineProps<{ id: string; action: Input['action']; pending?: Operation }>()
const emit = defineEmits<{ close: []; submitted: [result: Operation]; refresh: [] }>()
const { t, te, locale } = useI18n()
const wake = getFeatures().widgets('projects.wake')[0]
const { projects } = useProjects()
const projectMark = computed(() => projects.value.find(project => project.id === id)?.icon)
const expanded = ref(false)
const resources = ['members', 'repositories', 'services'] as const
const detailKeys = ['isolatedSpaces', 'busySpaces', 'otherSessions'] as const
const review = ref(pending)
const details = computed(() => detailKeys.filter(key => review.value?.[key]))
const checking = ref(false)
const submitting = ref(false)
const error = ref('')
const typed = ref('')
const deleting = action === 'delete'
const accepted = ref(false)
const direct = computed(() => {
  const row = review.value
  if (!deleting || !row || row.blockers.some(reason => reason !== 'checkout' && reason !== 'unknown')) return false
  return pending ? !!pending.direct : !!row.directConfirmation
})
const canWake = computed(() => deleting && !pending && (direct.value || review.value?.blockers.includes('checkout')))
const confirmation = computed(() => direct.value ? review.value?.directConfirmation : review.value?.confirmation)
const canConfirm = computed(() => {
  const row = review.value
  if (!row || checking.value || submitting.value) return false
  if (deleting && (!row.name || typed.value !== row.name)) return false
  if (direct.value ? !accepted.value : row.blockers.length) return false
  return !!(pending ? row.operation : confirmation.value)
})

function request(input: Input) {
  const body = JSON.stringify(deleting ? { ...input, cascade: true } : input)
  return req<Operation>('/projects/' + encodeURIComponent(id) + '/lifecycle', { method: 'POST', body })
}
async function inspect() {
  if (pending || checking.value || submitting.value) return
  checking.value = true
  expanded.value = false
  error.value = ''
  typed.value = ''
  accepted.value = false
  try {
    review.value = await request({ action })
  } catch {
    review.value = undefined
    error.value = t('projects.life.checkFailed')
  } finally {
    checking.value = false
  }
}
onMounted(inspect)

async function confirm() {
  const row = review.value
  if (!canConfirm.value || !row) return
  submitting.value = true
  try {
    emit('submitted', await request({
      action, name: typed.value,
      ...(direct.value && { direct: true }),
      ...(pending ? { resume: row.operation } : { confirmation: confirmation.value, expires: row.expires }),
    }))
  } catch {
    // A failed response can follow a committed action. Never reuse a stale confirmation.
    review.value = undefined
    error.value = t('projects.life.unconfirmed')
    emit('refresh')
  } finally {
    submitting.value = false
  }
}

function blocker(reason: string) {
  const key = reason === 'sessions' ? 'activeSessions' : reason
  return t(te('projects.life.' + key) ? 'projects.life.' + key : 'projects.life.unknown')
}
</script>

<template>
  <Teleport to="body">
    <div class="fixed inset-0 z-50" data-testid="project-confirm">
      <AppModal inline open appearance="action" :width="500" trap-focus :close-label="t('common.buttons.close')"
        :title="t(deleting ? 'projects.life.deleteProject' : 'projects.life.' + action)"
        :close-on-esc="!submitting" :close-on-backdrop="!submitting" @close="!submitting && emit('close')">
        <div class="space-y-[18px] text-[13px] leading-[21px] text-txt2 [overflow-wrap:anywhere]">
          <div v-if="error" class="space-y-3">
            <p role="alert" class="danger">{{ error }}</p>
            <AppButton v-if="!pending" icon="refresh" @click="inspect">{{ t('projects.life.recheck') }}</AppButton>
          </div>
          <p v-else-if="!review" role="status" class="flex min-h-[min(32vh,16rem)] items-center justify-center gap-2">
            <Icon name="spinner" />{{ t('projects.life.progress') }}
          </p>
          <template v-else>
            <section class="space-y-3">
              <div class="rounded-xl bg-elevated/70">
                <component :is="pending ? 'div' : 'button'" class="flex w-full items-center gap-3 rounded-xl px-3.5 py-3.5 text-left"
                  :class="{ 'hover:bg-elevated focus-visible:outline-accent': !pending }" data-testid="project-scope"
                  :aria-expanded="pending ? undefined : expanded" :title="pending ? undefined : t('projects.life.confirm')"
                  @click="!pending && (expanded = !expanded)">
                  <span class="grid size-10 shrink-0 place-items-center rounded-[11px]"
                    :style="{ background: 'color-mix(in srgb, ' + projectColor(id, projectMark) + ' 11%, transparent)' }">
                    <ProjectIcon :project-id="id" :draft="projectMark" :size="24" />
                  </span>
                  <span class="min-w-0 flex-1">
                    <span class="flex flex-wrap items-center gap-x-2">
                      <strong class="text-[15px] font-semibold text-txt">{{ review.name }}</strong>
                      <span v-if="review.running" class="flex items-center gap-1.5 text-xs">
                        <span class="size-1.5 rounded-full bg-ok" />{{ t('projects.life.running') }}
                      </span>
                    </span>
                    <span v-if="pending" class="mt-0.5 block text-xs leading-[18px]">
                      {{ t(pending.failed ? 'projects.life.failed' : 'projects.life.pending') }} · {{ t('projects.life.operation') }} {{ pending.operation }}
                    </span>
                    <span v-else class="mt-0.5 block text-xs leading-[18px] tabular-nums">
                      {{ t('projects.life.scopeSummary', { spaces: review.spaces ?? '—', sessions: review.sessions ?? '—', points: review.points ?? '—' }) }}
                    </span>
                  </span>
                  <Icon v-if="!pending" :name="expanded ? 'chevron-up' : 'chevron-down'" :size="16" :interactive="false" />
                </component>
                <dl v-if="expanded" class="mx-4 grid grid-cols-2 gap-x-6 gap-y-2 border-t border-line py-3 text-xs">
                  <div v-for="key in [...resources, ...details]" :key="key" class="flex items-center justify-between gap-1">
                    <dt>{{ t('projects.life.' + key) }}</dt>
                    <dd class="font-medium tabular-nums text-txt">{{ review[key] ?? '—' }}</dd>
                  </div>
                </dl>
              </div>
              <div class="text-pretty" :class="{ 'max-[480px]:[&>p]:inline': locale.startsWith('zh') }">
                <p>{{ t('projects.life.' + action + 'Note') }}</p>
                <p v-if="deleting">{{ t('projects.life.closeSessions') }}</p>
                <p v-if="deleting && review.members > 1">{{ t('projects.life.teamDelete') }}</p>
              </div>
            </section>
            <fieldset v-if="review.blockers.length || direct" :disabled="checking || submitting"
              class="min-w-0 divide-y divide-line overflow-hidden rounded-xl border border-line">
              <div v-if="!pending && !direct" class="space-y-1 px-4 py-3">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <h3 class="font-medium text-txt">{{ t('projects.life.blocked') }}</h3>
                  <AppButton size="sm" variant="ghost" icon="refresh" :loading="checking" @click="inspect">{{ t('projects.life.recheck') }}</AppButton>
                </div>
                <ul role="alert" class="space-y-1" :class="{ 'list-disc pl-4': review.blockers.length > 1 }">
                  <li v-for="reason in review.blockers" :key="reason">{{ blocker(reason) }}</li>
                </ul>
              </div>
              <div v-if="canWake" class="flex items-center gap-1 py-3 pl-4 pr-3">
                <component v-if="wake" :is="wake.component" :project-id="id" class="min-w-0 flex-1"
                  :label="direct ? t(review.blockers.includes('checkout') ? 'projects.life.stopped' : 'projects.life.unverified') : undefined"
                  @recheck="inspect" />
                <span v-else class="flex-1">{{ t('projects.life.unverified') }}</span>
                <button v-if="direct" type="button" class="grid size-8 shrink-0 place-items-center rounded-lg text-txt2 hover:bg-elevated"
                  :aria-label="t('projects.life.recheck')" :title="t('projects.life.recheck')" @click="inspect">
                  <Icon :name="checking ? 'spinner' : 'refresh'" :size="15" />
                </button>
              </div>
              <AppSwitchRow v-if="direct" v-model="accepted" test-id="project-delete-direct" :disabled="checking || submitting"
                :label="t('projects.life.direct')" :description="t('projects.life.directRisk')" destructive />
            </fieldset>
            <label v-if="deleting && (!review.blockers.length || direct)" class="block text-txt">
              <i18n-t keypath="projects.life.name" tag="span" scope="global">
                <template #name><strong class="select-all font-semibold">{{ review.name }}</strong></template>
              </i18n-t>
              <span class="relative mt-2 block">
                <input v-model="typed" data-testid="project-delete-name" :placeholder="t('projects.life.placeholder')" :disabled="submitting || checking"
                  autocomplete="off" autocapitalize="off" :spellcheck="false"
                  class="block h-10 w-full rounded-[10px] border border-line-strong bg-surface pl-3 pr-10 text-base text-txt outline-none focus:border-accent focus:ring-[3px] focus:ring-accent/10 sm:text-sm" />
                <span v-if="typed && typed === review.name" class="pointer-events-none absolute right-3 top-1/2 grid size-5 -translate-y-1/2 place-items-center rounded-full bg-ok/10 text-ok" aria-hidden="true">
                  <Icon name="check" :size="14" :interactive="false" />
                </span>
              </span>
            </label>
          </template>
        </div>
        <template #footer>
          <AppButton :disabled="submitting" @click="emit('close')">{{ t('projects.life.cancel') }}</AppButton>
          <AppButton data-testid="project-lifecycle-submit" class="max-[380px]:px-2 max-[380px]:text-[13px]" :variant="deleting ? 'danger' : 'primary'"
            :class="{ 'action-danger': deleting }" :disabled="!canConfirm" :loading="submitting" @click="confirm">
            {{ t('projects.life.' + action) }}
          </AppButton>
        </template>
      </AppModal>
    </div>
  </Teleport>
</template>

<style scoped>
.danger { color: light-dark(#bc2929, #ff9292); }
</style>
