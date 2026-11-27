/** i18n keys for the "projects" area (EN + ES). Keys must be prefixed: see web/design/NORIX_UI.md §5. */
export const en = {
  'projects.kind': 'Project',
  'projects.menu.general': 'General',
  'projects.menu.shared': 'Shared variables',
  'projects.menu.danger': 'Danger zone',
  'projects.backProjects': 'Projects',
} as const

export const es: Record<keyof typeof en, string> = {
  'projects.kind': 'Proyecto',
  'projects.menu.general': 'General',
  'projects.menu.shared': 'Variables compartidas',
  'projects.menu.danger': 'Zona de peligro',
  'projects.backProjects': 'Proyectos',
}