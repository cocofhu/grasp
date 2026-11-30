<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import SettingsPageHeader from '@/components/settings/SettingsPageHeader.vue'
import SettingsSection from '@/components/settings/SettingsSection.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { authApi, type Account } from '@/lib/api/api'
import { useAuth } from '@/lib/composables/useAuth'

const { t } = useI18n()
const router = useRouter()
const { user, clearUser } = useAuth()
const admin = computed(() => user.value?.isAdmin === true)
const accounts = ref<Account[]>([])
const busy = ref(false)
const loading = ref(false)
const error = ref('')
const message = ref('')
const currentPassword = ref('')
const newPassword = ref('')
const username = ref('')
const memberPassword = ref('')
const isAdmin = ref(false)
const resetTarget = ref('')
const resetPassword = ref('')

function errorText(cause: unknown) {
  const code = (cause as { code?: string })?.code
  const key = `pages.account.errors.${code}`
  return code && ['invalid_username', 'invalid_password', 'invalid_credentials', 'last_admin', 'account_exists', 'forbidden'].includes(code)
    ? t(key)
    : t('pages.account.errors.unavailable')
}

async function loadAccounts() {
  loading.value = true
  error.value = ''
  try {
    accounts.value = await authApi.accounts()
  } catch (cause) {
    error.value = errorText(cause)
  } finally {
    loading.value = false
  }
}

watch(admin, (allowed) => {
  if (allowed) void loadAccounts()
  else accounts.value = []
}, { immediate: true })

async function perform(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  message.value = ''
  try {
    await action()
  } catch (cause) {
    error.value = errorText(cause)
  } finally {
    busy.value = false
  }
}

async function signInAgain() {
  clearUser()
  await router.replace('/login')
}

function changeOwnPassword() {
  return perform(async () => {
    await authApi.changePassword(currentPassword.value, newPassword.value)
    currentPassword.value = ''
    newPassword.value = ''
    await signInAgain()
  })
}

function createAccount() {
  return perform(async () => {
    const account = await authApi.createAccount(username.value, memberPassword.value, isAdmin.value)
    accounts.value = [...accounts.value, account].sort((a, b) => a.username.localeCompare(b.username))
    username.value = ''
    memberPassword.value = ''
    isAdmin.value = false
    message.value = t('pages.account.saved')
  })
}

function updateAccount(account: Account, patch: Partial<Pick<Account, 'disabled' | 'is_admin'>>) {
  return perform(async () => {
    const next = await authApi.updateAccount(account.username, patch)
    accounts.value = accounts.value.map((item) => item.username === next.username ? next : item)
    if (next.username === user.value?.username) await signInAgain()
    else message.value = t('pages.account.saved')
  })
}

function openReset(username: string) {
  error.value = ''
  resetPassword.value = ''
  resetTarget.value = username
}

function resetAccountPassword() {
  return perform(async () => {
    await authApi.resetPassword(resetTarget.value, resetPassword.value)
    resetTarget.value = ''
    resetPassword.value = ''
    message.value = t('pages.account.saved')
  })
}
</script>

<template>
  <div data-testid="account-settings">
    <SettingsPageHeader class="mb-6" icon="user" :title="t('pages.account.title')" />
    <p v-if="message" class="mb-4 text-sm text-txt2" role="status">{{ message }}</p>
    <p v-if="error && !resetTarget" class="mb-4 text-sm text-err" role="alert">{{ error }}</p>
    <SettingsSection icon="key" :title="t('pages.account.changePassword')">
      <form class="grid max-w-md gap-3 py-4" @submit.prevent="changeOwnPassword">
        <label class="grid gap-1 text-xs text-txt2">
          {{ t('pages.account.currentPassword') }}
          <input v-model="currentPassword" class="input" type="password" autocomplete="current-password" required />
        </label>
        <label class="grid gap-1 text-xs text-txt2">
          {{ t('pages.account.newPassword') }}
          <input v-model="newPassword" class="input" type="password" autocomplete="new-password" required />
        </label>
        <p class="text-xs text-txt3">{{ t('pages.account.passwordHint') }}</p>
        <AppButton class="justify-self-start" variant="primary" type="submit" :disabled="busy">
          {{ t('pages.account.changePassword') }}
        </AppButton>
      </form>
    </SettingsSection>

    <SettingsSection v-if="admin" class="mt-5" icon="user" :title="t('pages.account.manage')">
      <form class="grid items-end gap-3 py-4 sm:grid-cols-2 lg:grid-cols-[1fr_1fr_auto_auto]" @submit.prevent="createAccount">
        <label class="grid gap-1 text-xs text-txt2">
          {{ t('pages.login.username') }}
          <input v-model.trim="username" class="input" autocomplete="off" required />
        </label>
        <label class="grid gap-1 text-xs text-txt2">
          {{ t('pages.login.password') }}
          <input v-model="memberPassword" class="input" type="password" autocomplete="new-password" required />
        </label>
        <label class="flex items-center gap-2 pb-2 text-xs text-txt2">
          <input v-model="isAdmin" type="checkbox" /> {{ t('pages.account.admin') }}
        </label>
        <AppButton variant="primary" type="submit" :disabled="busy">{{ t('pages.account.create') }}</AppButton>
      </form>
      <p v-if="loading" role="status" class="py-3 text-sm text-txt3">{{ t('pages.account.loading') }}</p>
      <AppButton v-else-if="!accounts.length" variant="outline" @click="loadAccounts">{{ t('pages.account.retry') }}</AppButton>
      <ul v-else class="divide-y divide-line">
        <li v-for="account in accounts" :key="account.username" class="flex flex-wrap items-center justify-between gap-3 py-3">
          <div class="min-w-0">
            <div class="break-all text-sm font-medium text-txt">{{ account.username }}</div>
            <p class="text-xs text-txt3">
              {{ t(account.is_admin ? 'pages.account.admin' : 'pages.account.member') }} · {{ t(account.disabled ? 'pages.account.disabled' : 'pages.account.enabled') }}
            </p>
          </div>
          <div class="flex flex-wrap gap-2">
            <AppButton size="sm" variant="outline" :disabled="busy" @click="updateAccount(account, { is_admin: !account.is_admin })">
              {{ t(account.is_admin ? 'pages.account.makeMember' : 'pages.account.makeAdmin') }}
            </AppButton>
            <AppButton size="sm" variant="outline" :disabled="busy" @click="updateAccount(account, { disabled: !account.disabled })">
              {{ t(account.disabled ? 'pages.account.enable' : 'pages.account.disable') }}
            </AppButton>
            <AppButton v-if="account.username !== user?.username" size="sm" variant="outline" :disabled="busy" @click="openReset(account.username)">
              {{ t('pages.account.reset') }}
            </AppButton>
          </div>
        </li>
      </ul>
    </SettingsSection>

    <AppModal :open="!!resetTarget" :title="t('pages.account.resetFor', { username: resetTarget })" :width="420" close-on-esc trap-focus @close="resetTarget = ''; resetPassword = ''; error = ''">
      <form class="grid gap-3 py-2" @submit.prevent="resetAccountPassword">
        <label class="grid gap-1 text-xs text-txt2">
          {{ t('pages.account.newPassword') }}
          <input v-model="resetPassword" class="input" type="password" autocomplete="new-password" required />
        </label>
        <p class="text-xs text-txt3">{{ t('pages.account.passwordHint') }}</p>
        <p v-if="error" class="text-sm text-err" role="alert">{{ error }}</p>
        <AppButton class="justify-self-end" variant="primary" type="submit" :disabled="busy">{{ t('pages.account.reset') }}</AppButton>
      </form>
    </AppModal>
  </div>
</template>
