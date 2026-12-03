/** User-visible sandbox purpose / source i18n keys (display mapping only). */

export function sandboxPurposeLabelKey(purpose: string): string {
  if (purpose === 'run') return 'pages.sandboxes.purpose.run'
  return 'pages.sandboxes.purpose.solo'
}

export function sandboxSourceTextKey(purpose: string): string | null {
  if (purpose === 'run') return null
  return 'pages.sandboxes.source.solo'
}
