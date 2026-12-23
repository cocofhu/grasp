<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppDrawer from '@/components/ui/AppDrawer.vue'
import RepositoryForm from './RepositoryForm.vue'
import type { Repository } from '@/plugins/api/transport/apiTypes'

defineProps<{ open: boolean; repository?: Repository | null }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved', repo: Repository): void }>()
const { t } = useI18n()
</script>

<template>
  <AppDrawer :open="open" :title="repository ? t('pages.repositories.edit') : t('pages.repositories.new')" :width="520" @close="emit('close')">
    <div class="px-5 pt-4">
      <RepositoryForm v-if="open" :repository="repository" @cancel="emit('close')" @saved="emit('saved', $event)" />
    </div>
  </AppDrawer>
</template>
