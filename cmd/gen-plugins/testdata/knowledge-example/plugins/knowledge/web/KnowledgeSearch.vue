<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import SettingsPageHeader from '@/components/ui/settings/SettingsPageHeader.vue'
import { featureHttp } from '@/plugins/api/http'

const { t } = useI18n()
const query = ref('')
const result = ref('')
const pending = ref(false)
async function search() {
  if (pending.value) return
  pending.value = true
  try {
    const data = await featureHttp.request<{ result: string }>('/knowledge?q=' + encodeURIComponent(query.value))
    result.value = data.result
  } catch {
    result.value = t('pages.knowledge.error')
  } finally {
    pending.value = false
  }
}
</script>

<template>
  <section class="flex flex-col gap-6">
    <SettingsPageHeader
      icon="search"
      :title="t('route.knowledge')"
      :description="t('pages.knowledge.description')"
    />
    <form class="flex max-w-2xl flex-col gap-3 rounded-xl border border-line bg-surface p-5" @submit.prevent="search">
      <label for="knowledge-title" class="text-sm font-medium text-txt">{{ t('pages.knowledge.title') }}</label>
      <div class="flex flex-wrap gap-3">
        <input
          id="knowledge-title"
          v-model="query"
          required
          class="min-w-0 flex-1 rounded-lg border border-line bg-elevated px-3 text-sm text-txt focus:border-accent"
        >
        <AppButton type="submit" variant="primary" icon="search" :loading="pending">
          {{ t('pages.knowledge.find') }}
        </AppButton>
      </div>
      <div v-if="result" class="mt-2 flex flex-col gap-1 border-t border-line pt-4">
        <span class="text-xs text-txt3">{{ t('pages.knowledge.reply') }}</span>
        <output class="text-sm text-txt" aria-live="polite">{{ result }}</output>
      </div>
    </form>
  </section>
</template>
