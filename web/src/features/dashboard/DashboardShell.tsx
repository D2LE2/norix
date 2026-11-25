import { useEffect, useMemo, useState } from 'react'
import { Link, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { Bell, LogOut, Moon, Plus, Search, Sun } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from '@/components/ui/breadcrumb'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  SidebarInset,
  SidebarProvider,
  SidebarTrigger,
} from '@/components/ui/sidebar'
import { Separator } from '@/components/ui/separator'
import type { SessionUser } from '../auth/services/session'
import { renewSession } from '../auth/services/auth-api'
import { sessionStore } from '../auth/services/session'
import { listNodes } from '../nodes/services/nodes-api'
import { listProjects } from '../projects/services/projects-api'
import { fetchControlPlaneStatus } from '../../shared/lib/status'
import { LanguageToggle, useLocale } from '../../shared/i18n'
import type { MessageKey } from '../../shared/i18n'
import { AppSidebar } from './AppSidebar'
import { CommandPalette } from './CommandPalette'
import { NavProgress } from './NavProgress'

interface DashboardShellProps {
  user: SessionUser
  onSignOut: () => void
}

function roleKey(role: number): MessageKey {
  if (role === 1) return 'nav.role.owner'
  if (role === 2) return 'nav.role.admin'
  if (role === 3) return 'nav.role.member'
  return 'nav.role.user'
}

function initials(user: SessionUser) {
  const source = user.name || user.email || 'N'
  return source
    .split(/[\s@]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((part) => part[0]?.toUpperCase() ?? '')
    .join('')
}

function orgSlug(user: SessionUser) {
  const source = (user.name || user.email || 'workspace').toLowerCase()
  return source.replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 24) || 'workspace'
}

function readSidebarOpen() {
  return window.localStorage.getItem('norix-sidebar') !== 'collapsed'
}

const CRUMB_LABELS: Record<string, string> = {
  overview: 'Overview',
  projects: 'Projects',
  ops: 'Deployments',
  databases: 'Databases',
  domains: 'Domains',
  nodes: 'Nodes',
  network: 'Networks',
  sandboxes: 'Sandboxes',
  previews: 'Previews',
  wasm: 'Runtimes',
  observability: 'Observability',
  teams: 'Access',
  settings: 'Settings',
  notifications: 'Notifications',
}

export function DashboardShell({ user, onSignOut }: DashboardShellProps) {
  const { t } = useLocale()
  const location = useLocation()
  const navigate = useNavigate()
  const [sidebarOpen, setSidebarOpen] = useState(() => typeof window !== 'undefined' && readSidebarOpen())
  const [dark, setDark] = useState(() => {
    if (typeof window === 'undefined') return true
    const stored = window.localStorage.getItem('norix-theme')
    if (stored === 'light') return false
    return true
  })
  const [projectCount, setProjectCount] = useState(0)
  const [nodesOnline, setNodesOnline] = useState(0)
  const [nodesTotal, setNodesTotal] = useState(0)
  const [cpVersion, setCpVersion] = useState('')
  const [commandOpen, setCommandOpen] = useState(false)

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark)
    window.localStorage.setItem('norix-theme', dark ? 'dark' : 'light')
  }, [dark])

  useEffect(() => {
    window.localStorage.setItem('norix-sidebar', sidebarOpen ? 'expanded' : 'collapsed')
  }, [sidebarOpen])

  useEffect(() => {
    const token = sessionStore.getToken()
    if (!token) return
    const renew = () => {
      void renewSession(token).catch(() => {
        sessionStore.clear()
        onSignOut()
      })
    }
    renew()
    const timer = window.setInterval(renew, 60 * 60 * 1000)
    return () => window.clearInterval(timer)
  }, [onSignOut])

  useEffect(() => {
    async function fleetPulse() {
      try {
        const [projects, nodes] = await Promise.all([listProjects(), listNodes()])
        setProjectCount(projects.length)
        setNodesTotal(nodes.length)
        setNodesOnline(nodes.filter((node) => node.status === 'online').length)
      } catch {
        /* ignore */
      }
    }
    void fleetPulse()
    const timer = window.setInterval(() => {
      void fleetPulse()
    }, 8000)
    return () => window.clearInterval(timer)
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

  const org = orgSlug(user)
  const crumbs = useMemo(() => {
    const parts = location.pathname.split('/').filter(Boolean)
    if (parts.length === 0) return [{ label: 'Overview', to: '/overview', current: true }]
    return parts.map((part, index) => {
      const to = `/${parts.slice(0, index + 1).join('/')}`
      const label = CRUMB_LABELS[part] ?? (part.length > 10 ? `${part.slice(0, 8)}…` : part)
      return { label, to, current: index === parts.length - 1 }
    })
  }, [location.pathname])

  return (
    <SidebarProvider open={sidebarOpen} onOpenChange={setSidebarOpen}>
      <NavProgress />
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:absolute focus:top-2 focus:left-2 focus:z-50 focus:rounded-md focus:bg-background focus:px-3 focus:py-2 focus:ring-2 focus:ring-ring"
      >
        Skip to content
      </a>
      <AppSidebar
        org={org}
        cpVersion={cpVersion}
        projectCount={projectCount}
        nodesOnline={nodesOnline}
        nodesTotal={nodesTotal}
      />
      <SidebarInset className="min-h-svh">
        <header className="sticky top-0 z-20 flex h-14 shrink-0 items-center gap-2 border-b bg-background/95 px-3 backdrop-blur supports-backdrop-filter:bg-background/80 md:px-4">
          <SidebarTrigger className="-ml-1" />
          <Separator orientation="vertical" className="mr-1 hidden h-4 sm:block" />
          <Breadcrumb className="hidden min-w-0 sm:block">
            <BreadcrumbList>
              {crumbs.map((crumb, index) => (
                <BreadcrumbItem key={crumb.to}>
                  {index > 0 ? <BreadcrumbSeparator /> : null}
                  {crumb.current ? (
                    <BreadcrumbPage className="truncate">{crumb.label}</BreadcrumbPage>
                  ) : (
                    <BreadcrumbLink asChild>
                      <Link to={crumb.to}>{crumb.label}</Link>
                    </BreadcrumbLink>
                  )}
                </BreadcrumbItem>
              ))}
            </BreadcrumbList>
          </Breadcrumb>

          <div className="ml-auto flex items-center gap-1.5 md:gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="hidden max-w-56 gap-2 text-muted-foreground lg:inline-flex"
              onClick={() => setCommandOpen(true)}
              aria-label={t('nav.search')}
            >
              <Search className="size-3.5" aria-hidden />
              <span className="truncate">{t('nav.search')}</span>
              <kbd className="rounded border bg-background px-1.5 font-mono text-[10px]">⌘K</kbd>
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="lg:hidden"
              onClick={() => setCommandOpen(true)}
              aria-label={t('nav.search')}
            >
              <Search />
            </Button>

            <Button asChild size="sm" className="hidden sm:inline-flex">
              <Link to="/projects">
                <Plus data-icon="inline-start" />
                {t('nav.newApp')}
              </Link>
            </Button>

            <LanguageToggle className="locale-toggle topbar-locale" />

            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={t('nav.alerts')}
              title={t('nav.observability')}
              asChild
            >
              <Link to="/observability">
                <Bell />
              </Link>
            </Button>

            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={dark ? t('nav.lightMode') : t('nav.darkMode')}
              onClick={() => setDark((value) => !value)}
            >
              {dark ? <Sun /> : <Moon />}
            </Button>

            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="ghost" size="sm" className="gap-2 px-1.5">
                  <Avatar className="size-7">
                    <AvatarFallback className="text-[10px]">{initials(user)}</AvatarFallback>
                  </Avatar>
                  <span className="hidden max-w-28 truncate text-left text-xs md:inline">
                    {user.name || user.email}
                  </span>
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-56">
                <DropdownMenuGroup>
                  <DropdownMenuLabel className="font-normal">
                    <div className="flex flex-col gap-0.5">
                      <span className="text-sm font-medium">{user.name || user.email}</span>
                      <span className="text-xs text-muted-foreground">{t(roleKey(user.role))}</span>
                    </div>
                  </DropdownMenuLabel>
                </DropdownMenuGroup>
                <DropdownMenuSeparator />
                <DropdownMenuGroup>
                  <DropdownMenuItem onClick={() => navigate('/teams')}>
                    {t('nav.access')}
                  </DropdownMenuItem>
                  <DropdownMenuItem onClick={() => navigate('/projects')}>
                    {t('nav.projects')}
                  </DropdownMenuItem>
                </DropdownMenuGroup>
                <DropdownMenuSeparator />
                <DropdownMenuItem variant="destructive" onClick={onSignOut}>
                  <LogOut />
                  {t('nav.signOut')}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </header>

        <div id="main-content" className="content flex-1 p-3 md:p-5 lg:p-6">
          <div className="page-enter mx-auto w-full max-w-7xl" key={location.pathname}>
            <Outlet />
          </div>
        </div>
      </SidebarInset>
      <CommandPalette open={commandOpen} onOpenChange={setCommandOpen} />
    </SidebarProvider>
  )
}
