/** i18n keys for application (workload) detail chrome and sections. */
export const en = {
  'application.kind': 'Application',
  'application.menu.general': 'General',
  'application.menu.deployments': 'Deployments',
  'application.menu.logs': 'Build logs',
  'application.menu.terminal': 'Terminal',
  'application.menu.configuration': 'Configuration',
  'application.menu.envVars': 'Environment variables',
  'application.action.links': 'Links',
  'application.action.rebuild': 'Rebuild from git',
  'application.action.restart': 'Restart',
  'application.action.stop': 'Stop',
  'application.action.delete': 'Delete',
  'application.backProjects': 'Projects',
} as const

export const es: Record<keyof typeof en, string> = {
  'application.kind': 'Aplicación',
  'application.menu.general': 'General',
  'application.menu.deployments': 'Despliegues',
  'application.menu.logs': 'Logs de build',
  'application.menu.terminal': 'Terminal',
  'application.menu.configuration': 'Configuración',
  'application.menu.envVars': 'Variables de entorno',
  'application.action.links': 'Enlaces',
  'application.action.rebuild': 'Reconstruir desde git',
  'application.action.restart': 'Reiniciar',
  'application.action.stop': 'Detener',
  'application.action.delete': 'Eliminar',
  'application.backProjects': 'Proyectos',
}
