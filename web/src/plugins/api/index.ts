import { defineComponent } from 'vue'
import type { ReferenceFeature } from './reference'

export type FeatureRegistry = {
  registerReference(feature: ReferenceFeature): void
}

export function createFeatureRegistry(): FeatureRegistry & {
  features(): Readonly<{ reference?: ReferenceFeature }>
} {
  const selected: { reference?: ReferenceFeature } = {}
  return {
    registerReference(feature) {
      if (selected.reference) throw new Error('Duplicate reference plugin')
      selected.reference = feature
    },
    features() {
      return { ...selected }
    },
  }
}

export const EmptyFeature = defineComponent({ render: () => null })
