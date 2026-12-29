/** "2.9" and "GB", with the comma of the language. */
export function sizeParts(locale: string, mb: number): [string, string] {
  const [value, unit] = mb >= 1000 ? [mb / 1024, 'GB'] : [mb, 'MB']
  return [new Intl.NumberFormat(locale, { maximumFractionDigits: unit === 'GB' ? 1 : 0 }).format(value), unit]
}

export const size = (locale: string, mb: number) => sizeParts(locale, mb).join(' ')

export const MIB = 1024 * 1024
