<script lang="ts">
import { defineComponent, h, type PropType } from 'vue'
import type { MessageReference } from '@/lib/api/apiTypes'
import { referenceLabel } from '@/lib/conversation/referenceTokens'
import { featurePlugins } from '@/plugins/registry.generated'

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

export default featurePlugins.reference?.chip ?? PlainReference
</script>
