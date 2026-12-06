import type { OutputCard, OutputCardTypeTag } from '@/lib/shared/types'

// Runs saved before card kinds became ids carry their Chinese labels.
const LEGACY_KINDS: Record<string, OutputCardTypeTag> = {
  结构化产物: 'structured',
  自定义产物: 'custom',
  Markdown: 'markdown',
  来源失败: 'failed',
}

/** Reads an output node's outputCards, mapping legacy kinds to their ids. */
export function readOutputCards(raw: unknown): OutputCard[] {
  if (!Array.isArray(raw)) return []
  return (raw as OutputCard[]).map((card) => ({ ...card, typeTag: LEGACY_KINDS[card.typeTag] ?? card.typeTag }))
}

/** Message keys naming a card kind: short for the list, full for the detail bar. */
export const outputCardKindKeys: Record<OutputCardTypeTag, { short: string; full: string }> = {
  structured: { short: 'pages.nodeOutput.outputCards.kindStructured', full: 'pages.nodeOutput.outputCards.detailStructured' },
  custom: { short: 'pages.nodeOutput.outputCards.kindCustom', full: 'pages.nodeOutput.outputCards.detailCustom' },
  markdown: { short: 'pages.nodeOutput.outputCards.kindMarkdown', full: 'pages.nodeOutput.outputCards.detailMarkdown' },
  failed: { short: 'pages.nodeOutput.outputCards.kindFailed', full: 'pages.nodeOutput.outputCards.detailFailed' },
}
