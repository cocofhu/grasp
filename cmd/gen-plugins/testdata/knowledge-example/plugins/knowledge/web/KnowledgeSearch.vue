<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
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
    result.value = t('knowledge.error')
  } finally {
    pending.value = false
  }
}
</script>

<template>
  <form class="flex flex-col gap-4 p-4" @submit.prevent="search">
    <h1>{{ t('route.knowledge') }}</h1>
    <input v-model="query" :aria-label="t('knowledge.find')" class="rounded-lg border border-line p-2">
    <button :disabled="pending" type="submit">{{ t('knowledge.find') }}</button>
    <output aria-live="polite">{{ result }}</output>
  </form>
</template>
