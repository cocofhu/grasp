import { computed, inject, type InjectionKey, type Ref } from 'vue'

export const conversationReadOnly = Symbol() as InjectionKey<Readonly<Ref<boolean>>>

export function useConversationReadOnly() {
  return inject(conversationReadOnly, computed(() => false))
}
