<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import BrandCharacterMark from '@/components/shell/BrandCharacterMark.vue'
import BrandLogo from '@/components/shell/BrandLogo.vue'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import TruncatedTextTooltip from '@/components/ui/TruncatedTextTooltip.vue'
import { authApi } from '@/lib/api/api'
import { authRedirectPath, useAuth } from '@/lib/composables/useAuth'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const { setUser, user, ready } = useAuth()

const username = ref('')
const password = ref('')
const setupCode = ref('')
const setupState = ref<'loading' | 'error' | 'required' | 'ready'>('loading')
const error = ref('')
const loading = ref(false)
const fieldError = ref(false)

const redirectTarget = computed(() => authRedirectPath(String(route.query.redirect || '')))
/** Brand-only until session probe finishes — avoids flashing the login form to logged-in users. */
const anonymous = computed(() => ready.value && !user.value)
const needsSetup = computed(() => setupState.value === 'required')
const showLoginForm = computed(() => anonymous.value && (needsSetup.value || setupState.value === 'ready'))

async function loadSetupStatus() {
  setupState.value = 'loading'
  try {
    setupState.value = (await authApi.setupStatus()).required ? 'required' : 'ready'
  } catch {
    setupState.value = 'error'
  }
}

watch(anonymous, (active) => {
  if (active) void loadSetupStatus()
}, { immediate: true })

if (user.value) {
  router.replace(redirectTarget.value)
}

async function onSubmit() {
  if (loading.value) return
  error.value = ''
  fieldError.value = false
  loading.value = true
  try {
    const res = needsSetup.value
      ? await authApi.setup(username.value.trim(), password.value, setupCode.value, redirectTarget.value)
      : await authApi.login(username.value.trim(), password.value, redirectTarget.value)
    setUser({ username: res.username, expiresAt: res.expires_at, isAdmin: !!res.is_admin })
    await router.replace(authRedirectPath(res.redirect || redirectTarget.value))
  } catch (e) {
    const code = (e as { code?: string })?.code
    if (code === 'setup_complete') {
      setupCode.value = ''
      password.value = ''
      setupState.value = 'ready'
    }
    if (code && ['setup_complete', 'invalid_setup_code', 'invalid_username', 'invalid_password', 'rate_limited'].includes(code)) {
      error.value = t(`pages.account.errors.${code}`)
    } else if (needsSetup.value || code === 'auth_unavailable') {
      error.value = t('pages.account.errors.unavailable')
    } else {
      error.value = t('pages.login.badCredentials')
    }
    fieldError.value = true
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="flex min-h-full items-center justify-center bg-base px-4 py-8 [background:radial-gradient(ellipse_80%_60%_at_50%_0%,rgba(123,97,255,.08),transparent),rgb(var(--c-base))]">
    <div class="w-full max-w-[400px] overflow-hidden rounded-xl border border-line bg-surface p-7 shadow-card">
      <div class="mb-7 flex items-center justify-center gap-3" data-testid="login-brand">
        <BrandCharacterMark :size="48" />
        <BrandLogo size="lg" align="start" />
      </div>

      <div v-if="anonymous && setupState === 'error'" class="grid gap-3">
        <p class="text-sm text-err" role="alert">{{ t('pages.account.errors.unavailable') }}</p>
        <AppButton variant="outline" block @click="loadSetupStatus">{{ t('pages.account.retry') }}</AppButton>
      </div>
      <template v-if="showLoginForm">
        <div class="mb-1 text-[15px] font-semibold text-txt">{{ t(needsSetup ? 'pages.account.setupTitle' : 'pages.login.title') }}</div>
        <div v-if="needsSetup" class="mb-6 space-y-1 text-[12px] text-txt3">
          <p>{{ t('pages.account.setupHint') }}</p>
          <code class="block break-all text-txt2">./start.sh setup-code</code>
          <code class="block break-all text-txt2">./start.sh dev setup-code</code>
        </div>
        <div v-else class="mb-6 text-[12px] text-txt3">{{ t('pages.login.subtitle') }}</div>

        <div
          v-if="route.query.redirect"
          data-testid="login-redirect-hint"
          class="mb-4 flex min-w-0 items-center gap-1.5 rounded-lg border border-info/25 bg-info/10 px-2.5 py-2 text-xs text-info"
        >
          <Icon :interactive="false" name="chevron-right" :size="14" class="shrink-0 rotate-[-45deg]" />
          <span class="shrink-0 whitespace-nowrap">{{ t('pages.login.redirectHint') }}</span>
          <TruncatedTextTooltip
            :text="redirectTarget"
            data-testid="login-redirect-path"
            class="min-w-0 flex-1 overflow-hidden text-ellipsis whitespace-nowrap font-mono text-[11px] text-txt2"
          />
        </div>

        <div v-if="error" class="mb-4 rounded-lg border border-err/30 bg-err/10 px-3 py-2.5 text-[13px] text-err">{{ error }}</div>
        <form @submit.prevent="onSubmit">
          <label v-if="needsSetup" class="mb-4 flex flex-col gap-1.5 text-xs font-medium text-txt2" for="setup-code">
            {{ t('pages.account.setupCode') }}
            <input id="setup-code" v-model.trim="setupCode" class="input w-full font-mono" autocomplete="off" spellcheck="false" required />
          </label>
          <div class="mb-4">
            <label class="mb-1.5 block text-xs font-medium text-txt2" for="username">{{ t('pages.login.username') }}</label>
            <input
              id="username"
              v-model="username"
              type="text"
              autocomplete="username"
              :placeholder="t('pages.login.usernamePlaceholder')"
              class="w-full rounded border border-line bg-base px-3 py-2 text-sm text-txt outline-none transition focus:border-accent focus:shadow-[0_0_0_2px_rgba(123,97,255,.3)]"
              :class="fieldError ? 'border-err' : ''"
            />
          </div>
          <div class="mb-4">
            <label class="mb-1.5 block text-xs font-medium text-txt2" for="password">{{ t('pages.login.password') }}</label>
            <input
              id="password"
              v-model="password"
              type="password"
              :autocomplete="needsSetup ? 'new-password' : 'current-password'"
              :required="needsSetup"
              :placeholder="t('pages.login.passwordPlaceholder')"
              class="w-full rounded border border-line bg-base px-3 py-2 text-sm text-txt outline-none transition focus:border-accent focus:shadow-[0_0_0_2px_rgba(123,97,255,.3)]"
              :class="fieldError ? 'border-err' : ''"
            />
          </div>
          <p v-if="needsSetup" class="mb-3 text-xs text-txt3">{{ t('pages.account.passwordHint') }}</p>
          <AppButton type="submit" variant="primary" block :disabled="loading">
            {{ loading ? t('pages.login.submitting') : t(needsSetup ? 'pages.account.setupSubmit' : 'pages.login.submit') }}
          </AppButton>
        </form>
      </template>
    </div>
  </div>
</template>
