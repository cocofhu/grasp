<script setup lang="ts">
import ProjectIconEditor from '../../contracts/ProjectIconEditor.vue'
import ProjectManager from '../../contracts/ProjectManager.vue'
import { useProjects } from '../../contracts/useProjects'

const { manager } = useProjects()
</script>

<template>
  <ProjectIconEditor />
  <ProjectManager v-if="manager" :key="manager.kind" />
</template>
