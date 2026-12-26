/** i18n keys for the "auth" area (EN + ES). Keys must be prefixed: see web/design/NORIX_UI.md §5. */
export const en = {
  'auth.noAnswer': 'The panel does not answer',
} as const

export const es: Record<keyof typeof en, string> = {
  'auth.noAnswer': 'El panel no responde',
}
