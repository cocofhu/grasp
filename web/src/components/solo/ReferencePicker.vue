<script lang="ts">
import { EmptyFeature } from '@/plugins/api'
import { featurePlugins } from '@/plugins/registry.generated'

export default featurePlugins.reference?.picker ?? EmptyFeature
</script>
