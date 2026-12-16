import type { ComputedRef, InjectionKey, ShallowRef } from 'vue'

/** An optional action supplied by a composer widget while the draft is empty. */
export interface EmptyComposerAction {
  label: string
  title: string
  testid: string
  disabled: boolean
  invoke: () => void
}

export const emptyComposerAction: InjectionKey<{
  ready: ComputedRef<boolean>
  action: ShallowRef<EmptyComposerAction | undefined>
}> = Symbol('empty-composer-action')
