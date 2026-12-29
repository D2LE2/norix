import { Code, ConnectError } from '@connectrpc/connect'
import { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { Link, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { Check, ChevronsUpDown, Menu, Search } from 'lucide-react'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Button } from '@/components/ui/button'
import { SidebarInset, SidebarProvider, useSidebar } from '@/components/ui/sidebar'
import type { SessionUser } from '../auth/services/session'
import { renewSession } from '../auth/services/auth-api'
import { sessionStore } from '../auth/services/session'
import { listNodes } from '../nodes/services/nodes-api'
import { listProjects } from '../projects/services/projects-api'
import { listDomains } from '../domains/services/domains-api'
import { normalizeDomainStatus } from '../domains/lib/domain-display'
import { fetchControlPlaneStatus } from '../../shared/lib/status'
import { useLocale, type MessageKey } from '../../shared/i18n'
import { ErrorBoundary } from '../../shared/ui/ErrorBoundary'
import { StatusBadge } from '../../shared/ui/StatusBadge'
import { LoadingRows } from '../../shared/ui/States'
import { AppSidebar, type MenuCounts } from './AppSidebar'
import { NavProgress } from './NavProgress'
import { TaskIndicator } from './TaskIndicator'
import { useActiveResourceChrome, type Crumb } from './resource-chrome'

// Most visits do not search: its code arrives the first time that it opens.
const CommandPalette = lazy(() => import('./CommandPalette').then((m) => ({ default: m.CommandPalette })))

interface DashboardShellProps {
  user: SessionUser
  onSignOut: () => void
}

function readSidebarOpen() {
  try {
    return window.localStorage.getItem('norix-sidebar') !== 'collapsed'
  } catch {
    return true
  }
}

function readDark() {
  try {
    return window.localStorage.getItem('norix-theme') !== 'light'
  } catch {
    return true
  }
}

const CRUMB_KEYS: Record<string, MessageKey> = {
  overview: 'shell.home',
  projects: 'nav.projects',
  ops: 'nav.backups',
  databases: 'nav.databases',
  domains: 'nav.domains',
  nodes: 'shell.nodes',
  network: 'nav.networks',
  sandboxes: 'nav.sandboxes',
  assistants: 'nav.assistants',
  previews: 'nav.previews',
  repositories: 'nav.repositories',
  wasm: 'nav.runtimes',
  observability: 'nav.observability',
  teams: 'shell.teamAccess',
  access: 'shell.teamAccess',
  settings: 'nav.settings',
  notifications: 'shell.notifications',
  welcome: 'welcome.title',
  'app-templates': 'shell.services',
  new: 'shell.newResource',
}

export function DashboardShell({ user, onSignOut }: DashboardShellProps) {
  const [sidebarOpen, setSidebarOpen] = useState(readSidebarOpen)
  const [dark, setDark] = useState(readDark)
  const [counts, setCounts] = useState<MenuCounts>({ nodesOnline: 0, nodesTotal: 0, failingApps: 0, failingDomains: 0 })
  const [cpVersion, setCpVersion] = useState('')
  const [commandOpen, setCommandOpen] = useState(false)
  const [searched, setSearched] = useState(false)
  if (commandOpen && !searched) setSearched(true)
  const location = useLocation()
  const { t } = useLocale()

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        setCommandOpen((open) => !open)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark)
    try {
      window.localStorage.setItem('norix-theme', dark ? 'dark' : 'light')
    } catch {
      /* storage unavailable */
    }
  }, [dark])

  useEffect(() => {
    try {
      window.localStorage.setItem('norix-sidebar', sidebarOpen ? 'expanded' : 'collapsed')
    } catch {
      /* storage unavailable */
    }
  }, [sidebarOpen])

  useEffect(() => {
    const token = sessionStore.getToken()
    if (!token) return
    const renew = () => {
      void renewSession(token).catch((cause) => {
        // Reloading the page, losing the network or updating Norix also ends here.
        if (ConnectError.from(cause).code !== Code.Unauthenticated) return
        sessionStore.clear()
        onSignOut()
      })
    }
    renew()
    const timer = window.setInterval(renew, 60 * 60 * 1000)
    return () => window.clearInterval(timer)
  }, [onSignOut])

  useEffect(() => {
    let cancelled = false
    async function pulse() {
      // The pages show their own errors; here each number keeps its last value.
      const [nodes, projects, domains] = await Promise.allSettled([listNodes(), listProjects(), listDomains()])
      if (cancelled) return
      setCounts((last) => ({
        nodesTotal: nodes.status === 'fulfilled' ? nodes.value.length : last.nodesTotal,
        nodesOnline: nodes.status === 'fulfilled' ? nodes.value.filter((node) => node.status === 'online').length : last.nodesOnline,
        failingApps: projects.status === 'fulfilled' ? projects.value.reduce((sum, project) => sum + project.failedWorkloads, 0) : last.failingApps,
        failingDomains: domains.status === 'fulfilled' ? domains.value.filter((route) => normalizeDomainStatus(route.status) === 'failed').length : last.failingDomains,
      }))
    }
    void pulse()
    const timer = window.setInterval(() => void pulse(), 15000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [])

  useEffect(() => {
    let cancelled = false
    void fetchControlPlaneStatus().then((body) => {
      if (cancelled || !body) return
      const ver = typeof body.version === 'string' ? body.version.trim() : ''
      if (ver) setCpVersion(ver.startsWith('v') ? ver : `v${ver}`)
    })
    return () => {
      cancelled = true
    }
  }, [])

  return (
    <SidebarProvider open={sidebarOpen} onOpenChange={setSidebarOpen}>
      <NavProgress />
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-[60] focus:rounded-md focus:bg-background focus:px-3 focus:py-2 focus:ring-2 focus:ring-ring"
      >
        {t('shell.skip')}
      </a>
      <AppSidebar
        user={user}
        onSignOut={onSignOut}
        cpVersion={cpVersion}
        counts={counts}
        dark={dark}
        onThemeChange={setDark}
        onOpenSearch={() => setCommandOpen(true)}
      />
      <SidebarInset className="min-h-svh min-w-0 bg-background">
        <TopBar onOpenSearch={() => setCommandOpen(true)} />
        <main id="main-content" tabIndex={-1} className="flex-1 px-4 pt-5 pb-10 outline-none sm:px-6 lg:px-8 lg:pt-6">
          <div className="mx-auto w-full max-w-[1400px]">
            <ErrorBoundary page={location.pathname}>
              <Suspense fallback={<LoadingRows rows={6} />}>
                <Outlet />
              </Suspense>
            </ErrorBoundary>
          </div>
        </main>
      </SidebarInset>
      {searched ? <Suspense fallback={null}><CommandPalette open={commandOpen} onOpenChange={setCommandOpen} /></Suspense> : null}
    </SidebarProvider>
  )
}

function TopBar({ onOpenSearch }: { onOpenSearch: () => void }) {
  const { t } = useLocale()
  const location = useLocation()
  const chrome = useActiveResourceChrome()
  const { toggleSidebar } = useSidebar()
  const [scrolled, setScrolled] = useState(false)

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 4)
    onScroll()
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [])

  const crumbs: Crumb[] = useMemo(() => {
    if (chrome?.crumbs?.length) return chrome.crumbs
    if (location.pathname === '/domains/new') return [{ label: t('nav.domains'), to: '/domains' }, { label: t('app.domains.add') }]
    if (location.pathname === '/nodes/new') return [{ label: t('shell.nodes'), to: '/nodes' }, { label: t('home.connectNode') }]
    const parts = location.pathname.split('/').filter(Boolean)
    return parts
      .map((part, index) => {
        const key = CRUMB_KEYS[part]
        if (!key && index > 0) return null
        return {
          label: key ? t(key) : part,
          to: `/${parts.slice(0, index + 1).join('/')}`,
        }
      })
      .filter((c): c is { label: string; to: string } => c !== null)
  }, [chrome?.crumbs, location.pathname, t])

  const pageLabel = chrome?.name ?? crumbs[crumbs.length - 1]?.label ?? 'Norix'

  return (
    <header
      className={`sticky top-0 z-30 flex h-14 shrink-0 items-center gap-2 px-3 transition-[background-color,box-shadow,border-color] md:h-15 md:px-6 lg:px-8 ${
        scrolled
          ? 'border-b border-[var(--nx-divider)] bg-background/85 shadow-[0_6px_16px_-12px_rgb(0_0_0/0.5)] backdrop-blur-md'
          : 'border-b border-transparent bg-background'
      }`}
    >
      {/* Mobile: menu, current page and search */}
      <div className="flex min-w-0 items-center gap-2 md:hidden">
        <Button id="open-menu" type="button" variant="outline" size="icon" onClick={toggleSidebar} aria-label={t('shell.openMenu')}>
          <Menu aria-hidden />
        </Button>
        <span className="truncate text-sm font-medium text-fg">{pageLabel}</span>
      </div>

      {/* Desktop: breadcrumb */}
      <nav aria-label={t('shell.breadcrumb')} className="hidden min-w-0 md:block">
        <ol className="flex min-w-0 items-center gap-1.5 text-sm">
          {crumbs.map((crumb, index) => {
            const last = index === crumbs.length - 1
            return (
              <li key={`${crumb.label}-${index}`} className="flex min-w-0 items-center gap-1.5">
                {index > 0 ? (
                  <span className="text-fg-faint" aria-hidden>
                    /
                  </span>
                ) : null}
                {last || !crumb.to ? (
                  <span aria-current={last ? 'page' : undefined} className="truncate font-medium text-fg">
                    {crumb.label}
                  </span>
                ) : (
                  <Link to={crumb.to} className="truncate font-medium text-fg-dim transition-colors hover:text-fg">
                    {crumb.label}
                  </Link>
                )}
                {crumb.switcher && crumb.switcher.length > 1 ? <CrumbSwitcher label={crumb.label} items={crumb.switcher} /> : null}
              </li>
            )
          })}
        </ol>
      </nav>

      {chrome?.status ? (
        <div className="ml-2 hidden xl:block">
          <StatusBadge status={chrome.status} label={chrome.statusLabel} live />
        </div>
      ) : null}

      <div className="ml-auto flex shrink-0 items-center gap-1.5">
        <TaskIndicator />
        {chrome?.actions ? <div className="hidden items-center gap-2 xl:flex">{chrome.actions}</div> : null}
        <Button type="button" variant="outline" size="icon" onClick={onOpenSearch} aria-label={t('find.title')} className="md:hidden">
          <Search aria-hidden />
        </Button>
      </div>
    </header>
  )
}

function CrumbSwitcher({ label, items }: { label: string; items: NonNullable<Crumb['switcher']> }) {
  const navigate = useNavigate()
  const { t } = useLocale()
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          className="-ml-0.5 flex size-6 items-center justify-center rounded text-fg-faint hover:bg-hover hover:text-fg"
          aria-label={t('shell.switchFrom', { name: label })}
        >
          <ChevronsUpDown className="size-3.5" aria-hidden />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-80 min-w-52">
        {items.map((item) => (
          <DropdownMenuItem key={item.to} onSelect={() => navigate(item.to)} className="justify-between">
            <span className="truncate">{item.label}</span>
            {item.current ? <Check className="text-brand-text" aria-hidden /> : null}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
