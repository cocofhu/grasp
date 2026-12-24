<script setup lang="ts">
import { computed } from 'vue'
import { resolveConversationToolbar, type ConversationToolbarContext } from '../../contracts/conversationToolbarRegistry'

const props = defineProps<{ context: ConversationToolbarContext }>()
const widgets = computed(() => resolveConversationToolbar(props.context).widgets)
</script>

<template>
  <component v-for="widget in widgets" :key="widget.id" :is="widget.component" v-bind="widget.props" />
</template>
