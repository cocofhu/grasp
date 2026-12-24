<script setup lang="ts">
defineProps<{ hint: string; paragraph?: boolean }>()
</script>

<template>
  <p v-if="paragraph">{{ hint }}</p>
  <template v-else>{{ hint }}</template>
</template>
