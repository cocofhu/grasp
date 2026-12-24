<script lang="ts">
import { EmptyFeature } from '@/plugins/api/index'
import { getFeatures } from '@/plugins/api/features'

export default getFeatures().reference?.picker ?? EmptyFeature
</script>
