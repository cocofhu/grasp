// Vite merges the selected plugins into the host JSON. TypeScript sees only
// the host fragment, so check the actual merged value used by the component.
export function catalogText(catalog: object, key: string): string {
  let value: unknown = catalog
  for (const segment of key.split('.')) {
    if (!value || typeof value !== 'object' || !Object.hasOwn(value, segment)) {
      throw new Error(`Missing translation: ${key}`)
    }
    value = Reflect.get(value, segment)
  }
  if (typeof value !== 'string' || !value.trim()) throw new Error(`Expected translated text: ${key}`)
  return value
}
