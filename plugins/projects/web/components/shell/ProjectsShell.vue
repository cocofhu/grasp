<script setup lang="ts">
import ProjectIconEditor from '../../contracts/ProjectIconEditor.vue'
import ProjectManager from '../../contracts/ProjectManager.vue'
import { useProjects } from '../../contracts/useProjects'

const { manager, creation } = useProjects()
</script>

<template>
  <ProjectIconEditor />
  <ProjectManager v-if="manager || creation" :key="manager?.kind ?? 'project'" />
</template>
