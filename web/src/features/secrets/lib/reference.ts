/** `${secret:STORE:PATH#KEY}`, as in internal/externalsecrets/provider.go. */
export type Reference = { store: string; path: string; key: string }

const EXACT = /^\$\{secret:([a-z0-9][a-z0-9-]{0,39}):([^#{}]{1,900})(?:#([^{}]{1,256}))?\}$/

/** Only when the whole text is one reference. */
export function parseReference(text: string): Reference | null {
  const [, store, path, key = ''] = EXACT.exec(text) ?? []
  return store ? { store, path, key } : null
}

export const writeReference = ({ store, path, key }: Reference) => `\${secret:${store}:${path}${key ? `#${key}` : ''}}`

export const showReference = ({ store, path, key }: Reference) => [store, path, key].filter(Boolean).join(' · ')
