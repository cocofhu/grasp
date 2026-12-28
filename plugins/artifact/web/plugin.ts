import { embedEnabled } from '@/plugins/api/product'
import { defineWebPlugin } from '@/plugins/api/web'
import { artifactFeature } from './feature'

export default defineWebPlugin({
  provides: ['artifact.preview'],
  register(registry) { registry.registerArtifacts(artifactFeature) },
  panels: [{ id: 'artifact.panel', target: 'conversation.panel', order: 40, component: artifactFeature.panel }],
  pages: [
    {
      id: 'artifact.artifacts', name: 'artifacts', path: '/artifacts',
      titleKey: 'route.artifacts', layout: 'settings',
      load: () => import('./views/ArtifactsView.vue'),
    },
    ...(embedEnabled ? [
      {
        id: 'artifact.embed-session-artifacts', name: 'embed-session-artifacts', path: '/embed/sessions/:sessionId/artifacts',
        titleKey: 'route.embedArtifacts', layout: 'embed',
        load: () => import('./views/EmbedSessionArtifactsView.vue'),
      },
    ] as const : []),
  ],
  menus: [
    {
      id: 'artifact.artifacts.settings', target: 'settings', page: 'artifact.artifacts',
      icon: 'artifact', labelKey: 'nav.artifacts', groupKey: 'nav.groupWorkspaceTools', order: 60,
    },
  ],
})
