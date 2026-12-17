import type { InjectionKey, Ref } from 'vue'
import type { Run } from '@/lib/shared/types'

export const workflowSessionRun = Symbol() as InjectionKey<Readonly<Ref<Run>>>
