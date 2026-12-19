<script setup lang="ts">
defineProps<{ html: string }>()
</script>

<template>
  <pre v-html="html" />
</template>
