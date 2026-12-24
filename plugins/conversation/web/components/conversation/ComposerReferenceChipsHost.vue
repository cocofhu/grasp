<script lang="ts">
import { defineComponent } from 'vue'
import { getFeatures } from '@/plugins/api/features'

// Composers pass their text input as the default slot, so builds without the
// reference plugin must still render it.
const InputOnly = defineComponent({
  inheritAttrs: false,
  setup: (_, { slots }) => () => slots.default?.(),
})

export default getFeatures().reference?.composerChips ?? InputOnly
</script>
