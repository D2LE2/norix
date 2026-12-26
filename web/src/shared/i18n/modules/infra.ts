/** i18n keys for the "infra" area (EN + ES). Keys must be prefixed: see web/design/NORIX_UI.md §5. */
export const en = {
  'infra.node.kind': 'Node',
  'infra.node.menu.overview': 'Overview',
  'infra.node.menu.shell': 'Shell',
  'infra.nodes.back': 'Nodes',
  'infra.domain.kind': 'Domain',
  'infra.domain.menu.general': 'General',
  'infra.domains.back': 'Domains',
} as const

export const es: Record<keyof typeof en, string> = {
  'infra.node.kind': 'Nodo',
  'infra.node.menu.overview': 'Resumen',
  'infra.node.menu.shell': 'Terminal',
  'infra.nodes.back': 'Nodos',
  'infra.domain.kind': 'Dominio',
  'infra.domain.menu.general': 'General',
  'infra.domains.back': 'Dominios',
}