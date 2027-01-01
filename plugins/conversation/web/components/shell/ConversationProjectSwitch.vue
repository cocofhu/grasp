<script setup lang="ts">
import ProjectSwitch from '@plugins/projects/web/contracts/ProjectSwitch.vue'
import { computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useProjects } from '@plugins/projects/web/contracts/useProjects'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'
import { useSidebarNavigation } from '@/plugins/api/composables/useSidebarNavigation'
const emit = defineEmits<{ navigate: [] }>()
const { projects, lastProjectRoute: backTo, home, selection } = useProjects()
const { active, sessions } = useConversations()
const { chatFilter } = useSidebarNavigation()
const route = useRoute(),
  router = useRouter()
const current = computed(() => sessions.value.find((row) => row.id === route.params.id))
watch(
  [() => route.fullPath, () => current.value?.id, () => !!projects.value.length],
  () => {
    const project = current.value?.projectId
    if (project && route.params.id) {
      selection.value = project
      backTo.set(project, route.fullPath)
    }
    if (route.path === '/dashboard' && home.value) backTo.set(home.value.id, route.fullPath)
  },
  { immediate: true },
)
function occupied(id: string) {
  return active.value.some((s) => s.projectId === id && (s.busy || s.status === 'starting'))
}
async function choose(id: string) {
  chatFilter.value = null
  const inArchives = route.path === '/project' && route.query.tab === 'archives'
  if (id === home.value?.id && !inArchives) return
  if (home.value && route.path === '/dashboard') backTo.set(home.value.id, route.fullPath)
  const project = projects.value.find((p) => p.id === id)
  if (!project) return
  const visible = active.value.filter((c) => c.projectId === id && project.spaces.some((s) => s.id === c.spaceId))
  const last = backTo.get(id)
  const fallback = visible[0] ? '/conversations/' + visible[0].id : '/dashboard'
  selection.value = id
  if (route.path === '/project') {
    emit('navigate')
    await router.push({ path: '/project', query: { project: id } })
    return
  }
  await router.push(
    last && (last.startsWith('/dashboard') || visible.some((c) => last === '/conversations/' + c.id)) ? last : fallback,
  )
}
</script>

<template>
  <ProjectSwitch :occupied="occupied" @select="choose" @navigate="emit('navigate')" />
</template>
