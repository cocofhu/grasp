<script setup lang="ts">
import SessionAvatarEditor from '../../contracts/SessionAvatarEditor.vue'
import { useConversations } from '../../contracts/useConversations'
import { useHandoffNotifications } from '../../contracts/useHandoffNotifications'

useHandoffNotifications()
const { avatarTarget } = useConversations()
</script>

<template>
  <SessionAvatarEditor v-if="avatarTarget?.avatar" :key="avatarTarget.id" :session="avatarTarget" :avatar="avatarTarget.avatar" @close="avatarTarget = null" />
</template>
