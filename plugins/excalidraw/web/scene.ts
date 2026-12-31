export const limit = 8 * 1024 * 1024

/** Only local scene files belong in this viewer. Don't render remote embeds. */
export function readScene(text: string) {
  const scene = JSON.parse(text)
  if (scene?.type !== 'excalidraw' || !Array.isArray(scene.elements) ||
      !scene.elements.every((el: any) => typeof el?.type === 'string' && el.type.length > 0) ||
      (scene.files != null && (typeof scene.files !== 'object' || Array.isArray(scene.files))) ||
      !Object.values(scene.files ?? {}).every((file: any) =>
        typeof file?.dataURL === 'string' && file.dataURL.startsWith('data:image/'))) {
    throw new Error('Invalid diagram')
  }
  return { elements: scene.elements, files: scene.files ?? {}, appState: {
    viewBackgroundColor: scene.appState?.viewBackgroundColor ?? '#ffffff',
    gridSize: scene.appState?.gridSize ?? null,
  }, scrollToContent: true }
}

export async function loadScene(source: string, signal: AbortSignal) {
  const response = await fetch(source, { credentials: 'include', signal, headers: { Range: `bytes=0-${limit}` } })
  if (!response.ok || Number(response.headers.get('Content-Length')) > limit) throw new Error('Diagram unavailable')
  const blob = await response.blob()
  if (blob.size > limit) throw new Error('Diagram too large')
  return readScene(await blob.text())
}
