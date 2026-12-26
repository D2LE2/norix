/** i18n keys for the "access" area (EN + ES). Keys must be prefixed: see web/design/NORIX_UI.md §5. */
export const en = {
  'teams.desc': 'Teams and their limits, access tokens, sign-in with your company and two-step sign-in.',
} as const

export const es: Record<keyof typeof en, string> = {
  'teams.desc': 'Equipos y sus límites, tokens de acceso, inicio de sesión con tu empresa y en dos pasos.',
}
