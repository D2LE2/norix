/** "2.9" and "GB", with the comma of the language. */
export function sizeParts(locale: string, mb: number): [string, string] {
  // By hand: the first Intl.NumberFormat of a page is slow, and Home is the first page.
  const value = mb >= 1000 ? (mb / 1024).toFixed(1).replace('.0', '') : mb.toFixed(0)
  return [locale === 'es' ? value.replace('.', ',') : value, mb >= 1000 ? 'GB' : 'MB']
}

export const size = (locale: string, mb: number) => sizeParts(locale, mb).join(' ')

export const MIB = 1024 * 1024
