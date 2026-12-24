<script lang="ts">
import { defineComponent, h, type PropType } from 'vue'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'
import { referenceLabel } from '../../contracts/referenceTokens'
import { hasReferenceSource } from '../../contracts/referenceSources'
import { getFeatures } from '@/plugins/api/features'

// Messages swap each `@label` for a chip slot, so builds without the reference
// plugin must render the same `@label` text or the message loses it.
const PlainReference = defineComponent({
  inheritAttrs: false,
  props: {
    reference: { type: Object as PropType<MessageReference>, required: true },
    defaultRepo: { type: String, default: '' },
  },
  setup: (props) => () => h('span', { 'data-testid': 'conversation-reference-text' }, `@${referenceLabel(props.reference, props.defaultRepo)}`),
})

export default defineComponent({
  inheritAttrs: false,
  props: { reference: { type: Object as PropType<MessageReference>, required: true } },
  setup: (props, { attrs, slots }) => () => {
    const chip = hasReferenceSource(props.reference) && getFeatures().reference?.chip
    return h(chip || PlainReference, { ...attrs, reference: props.reference }, slots)
  },
})
</script>
