/** i18n keys for the "data" area (EN + ES). Keys must be prefixed: see web/design/NORIX_UI.md §5. */
export const en = {
  'data.database.kind': 'Database',
  'data.database.menu.general': 'General',
  'data.databases.back': 'Databases',
} as const

export const es: Record<keyof typeof en, string> = {
  'data.database.kind': 'Base de datos',
  'data.database.menu.general': 'General',
  'data.databases.back': 'Bases de datos',
}