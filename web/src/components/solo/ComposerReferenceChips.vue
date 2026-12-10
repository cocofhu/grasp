<script lang="ts">
import { defineComponent } from 'vue'
import { featurePlugins } from '@/plugins/registry.generated'

// Composers pass their text input as the default slot, so builds without the
// reference plugin must still render it.
const InputOnly = defineComponent({
  inheritAttrs: false,
  setup: (_, { slots }) => () => slots.default?.(),
})

export default featurePlugins.reference?.composerChips ?? InputOnly
</script>
