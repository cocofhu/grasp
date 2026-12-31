import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  requires: ['artifact.preview'],
  register(registry) {
    registry.registerArtifactPreview({
      id: 'excalidraw.scene',
      priority: 10,
      extensions: ['.excalidraw'],
      load: () => import('./Diagram.vue'),
    })
  },
})
