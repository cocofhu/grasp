import { filenameFromContentDisposition, req } from '../httpCore'

export interface DiagnosticPreview {
  mode: 'live' | 'archived'
  busy: boolean
  instances: number
  sources: { id: string; status: string; reason?: string }[]
  gaps: boolean
}

export function previewDiagnostics(path: string, signal?: AbortSignal) {
  return req<DiagnosticPreview>(`${path}/diagnostics/preview`, { signal })
}

export function exportDiagnostics(path: string, filename: string, options: { content: boolean; signal?: AbortSignal }) {
  return req(`${path}/diagnostics?content=${Number(options.content)}`, { signal: options.signal }, async response => ({
    blob: await response.blob(),
    filename: filenameFromContentDisposition(response.headers.get('Content-Disposition'), filename),
  }))
}
