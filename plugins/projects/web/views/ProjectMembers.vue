<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { api } from '../contracts/client'
import { useProjects } from '../contracts/useProjects'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import Icon from '@/components/ui/Icon.vue'

const props = defineProps<{ projectId: string }>()
const { t } = useI18n()
const router = useRouter()
const { refresh } = useProjects()
type Roster = Awaited<ReturnType<typeof api.members>>
type Member = Roster['members'][number]
type Role = Exclude<Member['role'], 'owner'>
const roster = ref<Roster>()
const search = ref('')
const name = ref('')
const candidate = ref<'checking' | 'available' | 'unavailable' | ''>('')
const duplicate = computed(() => roster.value?.members.some(m => m.username === name.value))
const role = ref<Role>('viewer')
const operation = ref<'add' | 'remove' | 'access'>('add')
const execution = ref(false)
const canGrant = computed(() => roster.value?.role === 'owner' && role.value !== 'viewer')
const action = computed(() => operation.value === 'access' ? (execution.value ? 'enable' : 'disable') : operation.value)
const saving = ref(false)
const dialog = ref(false)
const error = ref('')
const canAdd = computed(() => ['admin', 'owner'].includes(roster.value?.role ?? ''))
const editable = (m: Member) => canAdd.value && m.role !== 'owner' && (m.role !== 'admin' || roster.value?.role === 'owner')
const options = computed(() => ['viewer', 'developer', ...(roster.value?.role === 'owner' ? ['admin'] : [])]
  .map(value => ({ value, label: t('projects.members.' + value), hint: t('projects.members.' + value + 'Hint') })))
const filtered = computed(() => roster.value?.members.filter(m => m.username.toLowerCase().includes(search.value.trim().toLowerCase())))
const controller = new AbortController()
let timer: number | undefined
let version = 0
async function load() {
  const request = ++version
  try {
    const data = await api.members(props.projectId, controller.signal)
    if (request === version) roster.value = data
  } catch {
    if (request === version) {
      roster.value = undefined
      dialog.value = false
      error.value = t('projects.hub.failed')
    }
  }
}
onMounted(() => {
  void load()
  timer = window.setInterval(() => { if (!saving.value && !dialog.value) void load() }, 15000)
})
onBeforeUnmount(() => {
  controller.abort()
  window.clearInterval(timer)
})
function open(mode: typeof operation.value, target?: Member) {
  version++
  candidate.value = ''
  operation.value = mode
  name.value = target?.username ?? ''
  role.value = target && target.role !== 'owner' ? target.role : 'viewer'
  execution.value = mode === 'access' && !target?.execution
  dialog.value = true
}
async function checkAccount() {
  const r = roster.value
  const username = name.value
  if (!r || !username || duplicate.value || saving.value || candidate.value === 'checking') return
  const attempt = ++version
  candidate.value = 'checking'
  try {
    const { ok } = await api.changeMember(props.projectId, { revision: r.revision, username, checkOnly: true })
    if (attempt === version && username === name.value) candidate.value = ok ? 'available' : 'unavailable'
  } catch {
    if (attempt === version && username === name.value) candidate.value = 'unavailable'
  }
}
async function save(username: string, next?: string, run = false) {
  const r = roster.value
  if (saving.value || !r || !username) return
  saving.value = true
  error.value = ''
  try {
    await api.changeMember(props.projectId, { revision: r.revision, username, ...(next ? { role: next as Role, ...(run && next !== 'viewer' && r.role === 'owner' && { execution: true }) } : { remove: true }) })
    if (controller.signal.aborted) return
    if (username === r.actor) {
      await refresh()
      await router.replace('/project')
      return
    }
    void refresh()
  } catch {
    error.value = t('projects.members.failed')
  } finally {
    dialog.value = false
    if (!controller.signal.aborted) await load()
    saving.value = false
  }
}
</script>
<template>
  <section class="members">
    <div v-if="error" role="alert">{{ error }} <AppButton @click="error = ''; load()">{{ t('projects.hub.retry') }}</AppButton></div>
    <AppSkeleton v-if="!roster && !error" />
    <template v-if="roster">
      <div class="section-heading">
        <h2>{{ t('projects.members.title') }} <span class="total">{{ roster.members.length }}</span></h2>
        <label v-if="canAdd" class="member-search">
          <Icon name="search" :size="15" />
          <input v-model="search" type="search" :placeholder="t('projects.members.search')" :aria-label="t('projects.members.search')" />
        </label>
        <AppButton v-if="canAdd" class="compact-button" icon="plus" @click="open('add')">{{ t('projects.members.add') }}</AppButton>
      </div>
      <div class="panel">
        <table>
          <colgroup><col /><col class="date" /><col class="role" /><col class="actions" /></colgroup>
          <thead><tr>
            <th scope="col">{{ t('projects.members.title') }}</th>
            <th scope="col" class="date">{{ t('projects.members.joined') }}</th>
            <th scope="col"><span class="role-start">{{ t('projects.members.role') }}</span></th>
            <th scope="col">{{ t('projects.members.actions') }}</th>
          </tr></thead>
          <tbody>
            <tr v-for="(m, i) in filtered" :key="m.username">
              <td><div class="person">
                <span class="face" :class="'color-' + i % 4">{{ m.username[0].toUpperCase() }}</span>
                <span class="truncate" :title="m.username">{{ m.username }}</span>
                <small v-if="m.username === roster.actor">{{ t('projects.members.you') }}</small>
              </div></td>
              <td class="date">{{ new Date(m.joinedAt).toLocaleDateString() }}</td>
              <td>
                <AppSelect v-if="editable(m)" class="role-select" :menu-min-width="300" :disabled="saving" :model-value="m.role" :options="options"
                  :aria-label="m.username + ' ' + t('projects.members.role')" variant="ghost" @update:model-value="save(m.username, $event, m.execution)" />
                <span v-else class="role-start owner">{{ t('projects.members.' + m.role) }}</span>
                <button v-if="roster.role === 'owner' && (m.role === 'admin' || m.role === 'developer')"
                  class="access" :data-testid="'project-access-' + m.username" :disabled="saving"
                  :aria-label="m.username + ' ' + t(m.execution ? 'projects.members.disable' : 'projects.members.enable')"
                  @click="open('access', m)">{{ t(m.execution ? 'projects.members.disable' : 'projects.members.enable') }}</button>
                <span v-else-if="m.execution" class="access">{{ t('projects.members.enabled') }}</span>
              </td>
              <td><button v-if="editable(m) || (m.username === roster.actor && m.role !== 'owner')" class="remove" :disabled="saving"
                :aria-label="t(m.username === roster.actor ? 'projects.members.leave' : 'projects.members.remove') + ' ' + m.username" @click="open('remove', m)">
                <Icon :name="m.username === roster.actor ? 'logout' : 'trash'" :size="16" />
              </button></td>
            </tr>
          </tbody>
        </table>
        <div v-if="!filtered?.length" class="empty-row">{{ t('projects.members.none') }}</div>
      </div>
      <p class="mt-3 text-xs text-txt3">{{ t('projects.members.note') }}</p>
      <AppModal :open="dialog" :title="t('projects.members.' + action)" :width="460"
        trap-focus close-on-esc :close-label="t('projects.members.cancel')" @close="dialog = false">
        <p v-if="operation === 'remove'">{{ t('projects.members.confirm', { name }) }}</p>
        <div v-else-if="operation === 'access'" class="space-y-3">
          <strong class="break-all">{{ name }}</strong>
          <p>{{ t(execution ? 'projects.members.risk' : 'projects.members.revoke') }}</p>
        </div>
        <div v-else class="grid gap-3">
          <div class="flex items-center gap-2">
            <input class="input min-w-0 flex-1" v-model.trim="name" autocomplete="off" maxlength="191"
              :placeholder="t('projects.members.user')" :aria-label="t('projects.members.user')" @input="candidate = ''" @keydown.enter.prevent="checkAccount" />
            <AppButton variant="ghost" :disabled="saving || !name || duplicate || candidate === 'checking'"
              data-testid="check-project-member" @click="checkAccount">{{ t('projects.members.check') }}</AppButton>
          </div>
          <p v-if="candidate || duplicate" role="status" class="text-xs text-txt2">
            {{ t('projects.members.' + (duplicate ? 'unavailable' : candidate)) }}
          </p>
          <AppSelect v-model="role" :options="options" :aria-label="t('projects.members.role')" />
          <template v-if="canGrant">
            <label class="flex items-center gap-2 text-sm">
              <input v-model="execution" type="checkbox" class="accent-accent" data-testid="grant-execution" />
              {{ t('projects.members.enable') }}
            </label>
            <p class="text-xs leading-relaxed text-txt2">{{ t('projects.members.risk') }}</p>
          </template>
          <p v-else class="text-xs text-txt3">{{ t('projects.members.note') }}</p>
        </div>
        <template #footer>
          <AppButton variant="ghost" @click="dialog = false">{{ t('projects.members.cancel') }}</AppButton>
          <AppButton :disabled="saving || !name || (operation === 'add' && (duplicate || candidate === 'checking' || candidate === 'unavailable'))"
            data-testid="confirm-project-member"
            :variant="operation === 'remove' ? 'danger' : 'primary'" @click="save(name, operation === 'remove' ? undefined : role, execution)">
            {{ t('projects.members.' + action) }}
          </AppButton>
        </template>
      </AppModal>
    </template>
  </section>
</template>
<style scoped>
.members { container-type: inline-size; --role-pad: 9px; }
h2 { margin-right: auto; }
.member-search {
  width: clamp(160px, 36%, 272px);
  display: flex;
  gap: 8px;
  align-items: center;
  padding: 0 10px;
  height: 33px;
  border: 1px solid var(--control-line);
  border-radius: 8px;
  background: rgb(var(--c-surface));
  color: var(--muted);
}
.member-search:focus-within { border-color: var(--teal); box-shadow: 0 0 0 3px rgb(29 151 138 / .1); }
.member-search input { width: 100%; min-width: 0; font-size: 13px; color: rgb(var(--c-txt)); outline: 0; background: none; }
.member-search input::placeholder { color: var(--muted); }
table { width: 100%; table-layout: fixed; text-align: left; }
col.date { width: 26%; }
col.role { width: 24%; }
col.actions { width: 72px; }
th { height: 38px; font-size: 12px; color: var(--muted); font-weight: 500; background: var(--soft); }
td { height: 64px; border-top: 1px solid var(--line); }
th:first-child, td:first-child { padding-inline: var(--pad); }
th:last-child, td:last-child { text-align: center; }
.person { display: flex; align-items: center; gap: 10px; font-weight: 550; }
.person small { font-size: 11px; color: var(--muted); font-weight: 400; }
td.date { font-size: 13px; color: var(--muted); font-variant-numeric: tabular-nums; }
.role-start, .role-select :deep(.app-select-trigger) { padding-inline-start: var(--role-pad); border: 0; }
.owner, .role-select :deep(.app-select-trigger) { font-size: 14px; color: rgb(var(--c-txt2)); }
.role-select { max-width: 102px; }
.access { display: block; margin: 0 var(--role-pad) 4px; font-size: 12px; color: var(--teal); text-align: left; }
button.access:hover { text-decoration: underline; }
.remove { display: inline-grid; place-items: center; width: 34px; height: 34px; color: var(--muted); border-radius: 7px; }
.remove:hover { color: var(--danger); background: rgb(var(--c-err) / .07); }
@container (max-width: 560px) {
  .date { display: none; }
  col.role { width: 108px; }
  col.actions { width: 52px; }
  .section-heading { flex-wrap: wrap; }
  .member-search { order: 1; width: 100%; height: 37px; }
}
@container (max-width: 385px) {
  .members { --role-pad: 6px; }
  col.role { width: 86px; }
  col.actions { width: 44px; }
  .person { gap: 6px; }
  td { height: 58px; }
  .owner, .role-select :deep(.app-select-trigger) { font-size: 13px; }
  .remove { width: 40px; height: 44px; }
}
</style>
