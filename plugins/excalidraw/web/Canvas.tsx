import * as React from 'react'
import { createRoot } from 'react-dom/client'
import { Excalidraw, getSceneVersion, serializeAsJSON } from '@excalidraw/excalidraw'
import type { ExcalidrawImperativeAPI, ExcalidrawInitialDataState } from '@excalidraw/excalidraw/types'
import '@excalidraw/excalidraw/index.css'

// Use local fonts even on installations with no public internet access.
Object.assign(window, { EXCALIDRAW_ASSET_PATH: '/assets/excalidraw/' })

export function mountCanvas(element: HTMLElement, scene: ExcalidrawInitialDataState, readOnly: boolean,
  language: string, changed: () => void, failed: () => void) {
  const root = createRoot(element, { onUncaughtError: failed })
  let api: ExcalidrawImperativeAPI | undefined
  let previous: string | undefined
  root.render(
    <Excalidraw
      initialData={scene}
      excalidrawAPI={value => { api = value }}
      langCode={language === 'zh-CN' ? 'zh-CN' : 'en'}
      viewModeEnabled={readOnly}
      validateEmbeddable={false}
      onLinkOpen={(_, event) => event.preventDefault()}
      handleKeyboardGlobally={false}
      UIOptions={{ canvasActions: { loadScene: false, saveToActiveFile: false, export: false } }}
      onChange={(elements, state) => {
        const initial = previous === undefined
        const next = [getSceneVersion(elements), elements.length, state.viewBackgroundColor, state.gridSize].join(':')
        if (!initial && next !== previous && !readOnly) changed()
        previous = next
        if (initial && elements.length) api?.scrollToContent(elements, { fitToViewport: true, viewportZoomFactor: 0.88, maxZoom: 1 })
      }}
    />,
  )
  return {
    dispose: () => root.unmount(),
    snapshot() {
      if (!api) throw new Error('Diagram is still loading')
      return serializeAsJSON(api.getSceneElements(), api.getAppState(), api.getFiles(), 'local')
    },
  }
}
