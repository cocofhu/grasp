import { defineAsyncComponent } from 'vue'
import { defineWebPlugin } from '@/plugins/api/web'
import { api, vncPath } from './client'

export default defineWebPlugin({
  register(registry) {
    registry.registerDesktop({
      panel: defineAsyncComponent(() => import('./components/NovncPreviewPanel.vue')),
      status: api.sandboxDesktop,
      vncPath,
    })
  },
})
