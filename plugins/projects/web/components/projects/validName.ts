export function validName(value: string) {
  const name = value.trim()
  return !!name && Array.from(name).length <= 160 && !/[\r\n]/.test(value) && !value.includes('\0')
}
