<script setup lang="ts">
import ProjectIconEditor from '../../contracts/ProjectIconEditor.vue'
import ProjectManager from '../../contracts/ProjectManager.vue'
import { useProjects } from '../../contracts/useProjects'

const { manager, creations } = useProjects()
</script>

<template>
  <ProjectIconEditor />
  <ProjectManager v-if="manager || creations.size" :key="manager?.kind ?? 'project'" />
</template>
