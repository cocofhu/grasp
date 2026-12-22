// Stable FNV-1a slot independent of the order or visibility of other items.
export function paletteIndex(key: string, count: number): number {
  let hash = 0x811c9dc5
  for (const ch of key) {
    hash ^= ch.codePointAt(0)!
    hash = Math.imul(hash, 0x01000193) >>> 0
  }
  return hash % count
}
