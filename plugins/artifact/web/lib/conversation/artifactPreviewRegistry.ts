import type { Component } from 'vue'
import HtmlPreview from '@/components/ui/HtmlPreview.vue'
import ArtifactEmptyPreview from '../../components/conversation/ArtifactEmptyPreview.vue'
import ArtifactFilePreview from '../../components/conversation/ArtifactFilePreview.vue'
import ArtifactJsonPreview from '../../components/conversation/ArtifactJsonPreview.vue'
import ArtifactMarkdownPreview from '../../components/conversation/ArtifactMarkdownPreview.vue'
import StructuredArtifactView, { isStructuredArtifactName } from '../../components/conversation/StructuredArtifactView.vue'
import { isJsonArtifact } from '@/plugins/api/shared/highlightJson'

const mediaKinds = ['video', 'audio', 'pdf', 'file'] as const
type MediaKind = (typeof mediaKinds)[number]

type ArtifactPreviewBranch =
  | { kind: MediaKind }
  | { kind: 'html' }
  | { kind: 'structured'; doc: unknown }
  | { kind: 'json' }
  | { kind: 'image' }
  | { kind: 'markdown' }
  | { kind: 'empty' }

interface ArtifactPreviewInput {
  name: string
  kind?: string | null
  content: string
}

interface ArtifactPreviewRegistration {
  priority: number
  component: Component | keyof HTMLElementTagNameMap
  match(input: ArtifactPreviewInput): ArtifactPreviewBranch | null
}

export function isMediaPreviewKind(kind: unknown): kind is MediaKind {
  return mediaKinds.some((mediaKind) => mediaKind === kind)
}

export function isImagePreviewArtifact(name: string, kind?: string | null): boolean {
  return kind === 'image' || /\.(?:png|jpe?g|webp|gif)$/i.test(name)
}

export const artifactPreviewRegistry = {
  media: {
    priority: 10,
    component: ArtifactFilePreview,
    match: ({ kind }) => isMediaPreviewKind(kind) ? { kind } : null,
  },
  html: {
    priority: 20,
    component: HtmlPreview,
    match: ({ kind, content }) => kind === 'html' && content ? { kind: 'html' } : null,
  },
  structured: {
    priority: 30,
    component: StructuredArtifactView,
    match: ({ name, content }) => {
      if (!isStructuredArtifactName(name)) return null
      const raw = content.trim()
      if (!raw) return null
      try {
        return { kind: 'structured', doc: JSON.parse(raw) as unknown }
      } catch {
        return null
      }
    },
  },
  json: {
    priority: 40,
    component: ArtifactJsonPreview,
    match: ({ name, kind, content }) => content && isJsonArtifact({ name, kind: kind ?? undefined })
      ? { kind: 'json' }
      : null,
  },
  image: {
    priority: 50,
    component: 'img',
    match: ({ name, kind }) => isImagePreviewArtifact(name, kind) ? { kind: 'image' } : null,
  },
  markdown: {
    priority: 60,
    component: ArtifactMarkdownPreview,
    match: ({ content }) => content ? { kind: 'markdown' } : null,
  },
  empty: {
    priority: 70,
    component: ArtifactEmptyPreview,
    match: () => ({ kind: 'empty' }),
  },
} satisfies Record<string, ArtifactPreviewRegistration>

const previewsByPriority = Object.values<ArtifactPreviewRegistration>(artifactPreviewRegistry)
  .sort((a, b) => a.priority - b.priority)

export const emptyArtifactPreview = {
  branch: artifactPreviewRegistry.empty.match(),
  component: artifactPreviewRegistry.empty.component,
}

export function resolveArtifactPreview(input: ArtifactPreviewInput) {
  for (const { match, component } of previewsByPriority) {
    const branch = match(input)
    if (branch) return { branch, component }
  }
  return emptyArtifactPreview
}

export function resolveArtifactPreviewBranch(input: ArtifactPreviewInput): ArtifactPreviewBranch {
  return resolveArtifactPreview(input).branch
}
