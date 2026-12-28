<script setup lang="ts">
import ConversationDeleteDialog from './ConversationDeleteDialog.vue'
import SessionAvatarEditor from '../../contracts/SessionAvatarEditor.vue'
import { useConversations } from '../../contracts/useConversations'

const { avatarTarget, deleteTarget } = useConversations()
</script>

<template>
  <SessionAvatarEditor v-if="avatarTarget?.avatar" :key="avatarTarget.id" :session="avatarTarget" :avatar="avatarTarget.avatar" @close="avatarTarget = null" />
  <ConversationDeleteDialog v-if="deleteTarget" :key="deleteTarget.session.id" v-bind="deleteTarget" @close="deleteTarget = null" />
</template>
