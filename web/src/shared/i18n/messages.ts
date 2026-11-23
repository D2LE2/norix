export type Locale = 'en' | 'es'

export const LOCALE_STORAGE_KEY = 'norix-locale'

const en = {
  'lang.en': 'English',
  'lang.es': 'Español',
  'lang.switch': 'Language',

  'auth.checking': 'Checking Norix installation…',
  'auth.eyebrow': 'norix / control plane',
  'auth.welcome': 'Welcome',
  'auth.createAdmin': 'Create administrator',
  'auth.welcomeBody': 'Sign in to manage applications, workloads, and the platform.',
  'auth.setupBody': 'One-time setup: first organization and owner account.',
  'auth.reachError': 'Could not reach Norix',
  'auth.email': 'Email',
  'auth.password': 'Password',
  'auth.totp': 'Authenticator code',
  'auth.signIn': 'Sign in',
  'auth.signingIn': 'Signing in…',
  'auth.orSso': 'Or continue with SSO',
  'auth.signInWith': 'Sign in with {name}',
  'auth.totpHint': 'Enter the 6-digit code from your authenticator app',
  'auth.signInFailed': 'Could not sign in',
  'auth.ssoFailed': 'SSO sign-in failed',
  'auth.org': 'Organization',
  'auth.adminName': 'Administrator name',
  'auth.confirmPassword': 'Confirm password',
  'auth.creating': 'Creating…',
  'auth.createAdminBtn': 'Create administrator',
  'auth.passwordMismatch': 'Passwords do not match',
  'auth.passwordShort': 'Password must be at least 12 characters',
  'auth.createAdminFailed': 'Could not create administrator',

  'nav.close': 'Close navigation',
  'nav.open': 'Open navigation',
  'nav.organization': 'Organization',
  'nav.plan': 'Plan',
  'nav.nodesOnline': '{online}/{total} nodes online',
  'nav.overview': 'Overview',
  'nav.projects': 'Projects',
  'nav.deployments': 'Deployments',
  'nav.databases': 'Databases',
  'nav.domains': 'Domains',
  'nav.nodes': 'Regions & nodes',
  'nav.runtimes': 'Runtimes',
  'nav.networks': 'Networks',
  'nav.sandboxes': 'Sandboxes',
  'nav.previews': 'Previews',
  'nav.observability': 'Observability',
  'nav.access': 'Access',
  'nav.settings': 'Settings',
  'nav.expand': 'Expand',
  'nav.collapse': 'Collapse',
  'nav.signOut': 'Sign out',
  'nav.newApp': 'New app',
  'nav.search': 'Search apps, domains, nodes…',
  'nav.alerts': 'Alerts',
  'nav.lightMode': 'Light mode',
  'nav.darkMode': 'Dark mode',
  'nav.role.owner': 'owner',
  'nav.role.admin': 'admin',
  'nav.role.member': 'member',
  'nav.role.user': 'user',

  'common.cancel': 'Cancel',

  'projects.title': 'Projects',
  'projects.subtitle': 'Group workloads by product or team.',
  'projects.new': 'New project',
  'projects.search': 'Search projects…',
  'projects.empty': 'No projects yet. Create one to deploy workloads.',
  'projects.emptyTitle': 'No projects yet',
  'projects.noResults': 'No matching projects',
  'projects.noResultsHint': 'Try another search or clear the filter.',
  'projects.clearSearch': 'Clear search',
  'projects.resultCount': '{count} shown',
  'projects.createHint': 'Projects group workloads by product or team.',
  'projects.status': 'Status',
  'projects.stopped': 'Stopped',
  'projects.pending': 'Empty',
  'projects.openCol': 'Open',
  'projects.loadFailed': 'Could not load projects',
  'projects.createFailed': 'Could not create project',
  'projects.name': 'Name',
  'projects.create': 'Create project',
  'projects.creating': 'Creating…',
  'projects.workloads': 'Workloads',
  'projects.running': 'Running',
  'projects.failed': 'Failed',
  'projects.open': 'Open {name}',

  'nodes.title': 'Regions & nodes',
  'nodes.subtitle': 'Online agents (heartbeat < ~45s) before Deploy',
  'nodes.joinToken': 'Join token',
  'nodes.createJoin': 'Create join token',
  'nodes.createToken': 'Create token',
  'nodes.loadFailed': 'Could not load nodes',
  'nodes.joinFailed': 'Could not create join token',
  'nodes.empty': 'No agents. Create a join token and start norix-agent.',
  'nodes.emptyHint': 'Create a join token or wait for the control-plane local node.',
  'nodes.expires': 'expires {when}',
  'nodes.copyToken': 'Copy token',
  'nodes.copied': 'Copied',
  'nodes.joinHelp': 'Single-use token (~1h). After enroll, credentials in agent/.agent/node-state.json.',

  'deploy.imageNotReady': 'Image not ready yet. Wait for the build, then Deploy.',
  'deploy.failed': 'Could not deploy',
  'deploy.queued': 'Deploy queued on node {node} → host port {port}.',
  'deploy.inProgress': 'Deploy in progress',
  'deploy.noBuildYet': 'No build yet. Deploy from git to produce build logs.',

  'error.generic': 'Something went wrong',
  'error.unschedulable': 'No suitable node (unschedulable). Check online agents and runtime.',
  'error.noAgent': 'No runtime agent enrolled; create a join token and enroll a node first.',
  'error.quota': 'Team quota exceeded.',
} as const

export type MessageKey = keyof typeof en

const es: Record<MessageKey, string> = {
  'lang.en': 'English',
  'lang.es': 'Español',
  'lang.switch': 'Idioma',

  'auth.checking': 'Comprobando instalación de Norix…',
  'auth.eyebrow': 'norix / plano de control',
  'auth.welcome': 'Bienvenido',
  'auth.createAdmin': 'Crear administrador',
  'auth.welcomeBody': 'Inicia sesión para gestionar aplicaciones, workloads y la plataforma.',
  'auth.setupBody': 'Configuración única: primera organización y cuenta owner.',
  'auth.reachError': 'No se pudo contactar con Norix',
  'auth.email': 'Correo',
  'auth.password': 'Contraseña',
  'auth.totp': 'Código del autenticador',
  'auth.signIn': 'Iniciar sesión',
  'auth.signingIn': 'Entrando…',
  'auth.orSso': 'O continuar con SSO',
  'auth.signInWith': 'Entrar con {name}',
  'auth.totpHint': 'Introduce el código de 6 dígitos de tu app autenticadora',
  'auth.signInFailed': 'No se pudo iniciar sesión',
  'auth.ssoFailed': 'Falló el inicio de sesión SSO',
  'auth.org': 'Organización',
  'auth.adminName': 'Nombre del administrador',
  'auth.confirmPassword': 'Confirmar contraseña',
  'auth.creating': 'Creando…',
  'auth.createAdminBtn': 'Crear administrador',
  'auth.passwordMismatch': 'Las contraseñas no coinciden',
  'auth.passwordShort': 'La contraseña debe tener al menos 12 caracteres',
  'auth.createAdminFailed': 'No se pudo crear el administrador',

  'nav.close': 'Cerrar navegación',
  'nav.open': 'Abrir navegación',
  'nav.organization': 'Organización',
  'nav.plan': 'Plan',
  'nav.nodesOnline': '{online}/{total} nodos en línea',
  'nav.overview': 'Resumen',
  'nav.projects': 'Proyectos',
  'nav.deployments': 'Despliegues',
  'nav.databases': 'Bases de datos',
  'nav.domains': 'Dominios',
  'nav.nodes': 'Regiones y nodos',
  'nav.runtimes': 'Runtimes',
  'nav.networks': 'Redes',
  'nav.sandboxes': 'Sandboxes',
  'nav.previews': 'Previews',
  'nav.observability': 'Observabilidad',
  'nav.access': 'Acceso',
  'nav.settings': 'Ajustes',
  'nav.expand': 'Expandir',
  'nav.collapse': 'Colapsar',
  'nav.signOut': 'Cerrar sesión',
  'nav.newApp': 'Nueva app',
  'nav.search': 'Buscar apps, dominios, nodos…',
  'nav.alerts': 'Alertas',
  'nav.lightMode': 'Modo claro',
  'nav.darkMode': 'Modo oscuro',
  'nav.role.owner': 'owner',
  'nav.role.admin': 'admin',
  'nav.role.member': 'member',
  'nav.role.user': 'usuario',

  'common.cancel': 'Cancelar',

  'projects.title': 'Proyectos',
  'projects.subtitle': 'Agrupa workloads por producto o equipo.',
  'projects.new': 'Nuevo proyecto',
  'projects.search': 'Buscar proyectos…',
  'projects.empty': 'Aún no hay proyectos. Crea uno para desplegar workloads.',
  'projects.emptyTitle': 'Aún no hay proyectos',
  'projects.noResults': 'Ningún proyecto coincide',
  'projects.noResultsHint': 'Prueba otra búsqueda o limpia el filtro.',
  'projects.clearSearch': 'Limpiar búsqueda',
  'projects.resultCount': '{count} mostrados',
  'projects.createHint': 'Los proyectos agrupan workloads por producto o equipo.',
  'projects.status': 'Estado',
  'projects.stopped': 'Detenido',
  'projects.pending': 'Vacío',
  'projects.openCol': 'Abrir',
  'projects.loadFailed': 'No se pudieron cargar los proyectos',
  'projects.createFailed': 'No se pudo crear el proyecto',
  'projects.name': 'Nombre',
  'projects.create': 'Crear proyecto',
  'projects.creating': 'Creando…',
  'projects.workloads': 'Workloads',
  'projects.running': 'En ejecución',
  'projects.failed': 'Fallidos',
  'projects.open': 'Abrir {name}',

  'nodes.title': 'Regiones y nodos',
  'nodes.subtitle': 'Agentes en línea (heartbeat < ~45s) antes de Deploy',
  'nodes.joinToken': 'Token de join',
  'nodes.createJoin': 'Crear token de join',
  'nodes.createToken': 'Crear token',
  'nodes.loadFailed': 'No se pudieron cargar los nodos',
  'nodes.joinFailed': 'No se pudo crear el token de join',
  'nodes.empty': 'Sin agentes. Crea un token de join y arranca norix-agent.',
  'nodes.emptyHint': 'Crea un token de join o espera al nodo local del control plane.',
  'nodes.expires': 'caduca {when}',
  'nodes.copyToken': 'Copiar token',
  'nodes.copied': 'Copiado',
  'nodes.joinHelp': 'Token de un solo uso (~1h). Tras el enroll, credenciales en agent/.agent/node-state.json.',

  'deploy.imageNotReady': 'La imagen aún no está lista. Espera el build y luego Deploy.',
  'deploy.failed': 'No se pudo desplegar',
  'deploy.queued': 'Deploy en cola en nodo {node} → puerto host {port}.',
  'deploy.inProgress': 'Deploy en curso',
  'deploy.noBuildYet': 'Aún no hay build. Haz Deploy desde git para ver logs de build.',

  'error.generic': 'Algo salió mal',
  'error.unschedulable': 'Ningún nodo apto (unschedulable). Revisa agentes en línea y el runtime.',
  'error.noAgent': 'No hay agent enrollado; crea un token de join y enrolla un nodo primero.',
  'error.quota': 'Se superó la cuota del equipo.',
}

export const messages: Record<Locale, Record<MessageKey, string>> = { en, es }

export function readStoredLocale(): Locale {
  if (typeof window === 'undefined') return 'en'
  const raw = window.localStorage.getItem(LOCALE_STORAGE_KEY)
  return raw === 'es' ? 'es' : 'en'
}

export function formatMessage(
  locale: Locale,
  key: MessageKey,
  vars?: Record<string, string | number>,
): string {
  let text = messages[locale][key] ?? messages.en[key] ?? key
  if (vars) {
    for (const [name, value] of Object.entries(vars)) {
      text = text.replaceAll(`{${name}}`, String(value))
    }
  }
  return text
}

/** Map common control-plane English errors to locale keys when possible. */
export function localizeApiError(locale: Locale, raw: string): string {
  const msg = raw.trim()
  const lower = msg.toLowerCase()
  if (lower.includes('unschedulable')) return formatMessage(locale, 'error.unschedulable')
  if (lower.includes('no runtime agent enrolled')) return formatMessage(locale, 'error.noAgent')
  if (lower.includes('quota')) return formatMessage(locale, 'error.quota')
  return msg || formatMessage(locale, 'error.generic')
}
