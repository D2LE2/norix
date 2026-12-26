import { useEffect, useState } from 'react'
import { NavLink, useLocation, useNavigate } from 'react-router-dom'
import {
  Bell,
  Box,
  Boxes,
  ChevronLeft,
  CircleUserRound,
  Database,
  DatabaseBackup,
  Ellipsis,
  FolderKanban,
  GitPullRequest,
  Globe,
  Languages,
  LayoutDashboard,
  LayoutTemplate,
  LineChart,
  LogOut,
  Moon,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Server,
  Sun,
  Users,
  type LucideIcon,
} from 'lucide-react'
import { cn } from 'cn'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  useSidebar,
} from '@/components/ui/sidebar'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import type { SessionUser } from '../auth/services/session'
import { useLocale, type MessageKey } from '../../shared/i18n'
import { StatusBadge } from '../../shared/ui/StatusBadge'
import { useActiveResourceChrome, type ResourceMenuGroup } from './resource-chrome'

type NavItem = {
  to: string
  labelKey: MessageKey
  icon: LucideIcon
  end?: boolean
  badge?: string
  /** The badge says that something is wrong. */
  bad?: boolean
}

/** What needs attention in the menu. */
export type MenuCounts = { nodesOnline: number; nodesTotal: number; failingApps: number; failingDomains: number }

// Used now and then: they stay folded so the whole menu fits on a laptop.
const MORE: NavItem[] = [
  { to: '/app-templates', labelKey: 'shell.services', icon: LayoutTemplate },
  { to: '/previews', labelKey: 'nav.previews', icon: GitPullRequest },
  { to: '/sandboxes', labelKey: 'nav.sandboxes', icon: Boxes },
  { to: '/wasm', labelKey: 'nav.runtimes', icon: Box },
  { to: '/network', labelKey: 'nav.networks', icon: Network },
  { to: '/observability', labelKey: 'nav.observability', icon: LineChart },
]

const ORGANIZATION: NavItem[] = [
  { to: '/access', labelKey: 'shell.teamAccess', icon: Users },
  { to: '/settings/notifications', labelKey: 'shell.notifications', icon: Bell },
]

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

/** Norix mark: three nodes on a mesh. */
export function NorixMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={className} aria-hidden fill="none">
      <path d="M6 17.5 12 6.5l6 11H6Z" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" opacity="0.55" />
      <circle cx="12" cy="6.5" r="2.6" fill="currentColor" />
      <circle cx="6" cy="17.5" r="2.6" fill="currentColor" />
      <circle cx="18" cy="17.5" r="2.6" fill="currentColor" />
    </svg>
  )
}

export function AppSidebar({
  user,
  onSignOut,
  cpVersion,
  counts,
  dark,
  onThemeChange,
  onOpenSearch,
}: {
  user: SessionUser
  onSignOut: () => void
  cpVersion: string
  counts: MenuCounts
  dark: boolean
  onThemeChange: (dark: boolean) => void
  onOpenSearch: () => void
}) {
  const { t } = useLocale()
  const { pathname } = useLocation()
  const { state, toggleSidebar, isMobile, setOpenMobile } = useSidebar()
  const collapsed = state === 'collapsed' && !isMobile
  const chrome = useActiveResourceChrome()
  const [moreOpen, setMoreOpen] = useState(false)
  const inMore = MORE.some((item) => isActive(pathname, item.to))
  const showMore = moreOpen || inMore

  // Close the mobile drawer after navigating.
  useEffect(() => {
    if (isMobile) setOpenMobile(false)
  }, [pathname, isMobile, setOpenMobile])

  const daily: NavItem[] = [
    { to: '/overview', labelKey: 'shell.home', icon: LayoutDashboard, end: true },
    { to: '/projects', labelKey: 'nav.projects', icon: FolderKanban, ...failing(counts.failingApps) },
    {
      to: '/nodes',
      labelKey: 'shell.nodes',
      icon: Server,
      badge: counts.nodesTotal > 0 ? t('shell.nodesUp', { online: counts.nodesOnline, total: counts.nodesTotal }) : undefined,
      bad: counts.nodesOnline < counts.nodesTotal,
    },
    { to: '/domains', labelKey: 'nav.domains', icon: Globe, ...failing(counts.failingDomains) },
    { to: '/databases', labelKey: 'nav.databases', icon: Database },
    { to: '/ops', labelKey: 'nav.backups', icon: DatabaseBackup },
  ]
  function failing(n: number) {
    return n > 0 ? { badge: t('shell.failing', { n }), bad: true } : {}
  }
  const rows = (items: NavItem[]) =>
    items.map((item) => (
      <li key={item.to}>
        <NavRow {...item} label={t(item.labelKey)} collapsed={collapsed} pathname={pathname} />
      </li>
    ))

  const menu = chrome?.menu
  const parent = chrome?.crumbs?.at(-2)

  return (
    <Sidebar collapsible="icon" variant="sidebar" className="border-r-[var(--nx-sidebar-edge)]">
      <SidebarHeader className="gap-3 px-3 pt-4 pb-3">
        <div className="flex h-9 items-center justify-between gap-2 pl-2.5 group-data-[collapsible=icon]:h-auto group-data-[collapsible=icon]:flex-col group-data-[collapsible=icon]:pl-0">
          <NavLink to="/overview" className="flex min-w-0 items-center gap-2.5 rounded-md text-fg" aria-label="Norix">
            <NorixMark className="size-6 shrink-0 text-brand-text" />
            <span className="text-lg font-[650] tracking-tight group-data-[collapsible=icon]:hidden">norix</span>
          </NavLink>
          {!isMobile ? (
            <button
              type="button"
              onClick={toggleSidebar}
              className="flex size-9 shrink-0 items-center justify-center rounded-lg text-fg-faint hover:bg-accent hover:text-fg"
              aria-label={collapsed ? t('shell.expand') : t('shell.collapse')}
              title={`${collapsed ? t('shell.expand') : t('shell.collapse')} (Ctrl/⌘+B)`}
            >
              {collapsed ? <PanelLeftOpen className="size-[18px]" aria-hidden /> : <PanelLeftClose className="size-[18px]" aria-hidden />}
            </button>
          ) : null}
        </div>
        <SearchEntry collapsed={collapsed} onOpen={onOpenSearch} label={t('find.title')} />
      </SidebarHeader>

      <SidebarContent className="gap-0 px-3 pt-0.5 pb-2">
        {menu && chrome ? (
          <>
            {parent?.to ? (
              <nav aria-label={t('shell.backTo')}>
                <NavRow to={parent.to} end label={parent.label} icon={ChevronLeft} collapsed={collapsed} pathname="" />
              </nav>
            ) : null}
            <div className="px-3 pt-2 pb-3 group-data-[collapsible=icon]:hidden">
              <strong className="block text-[17px] leading-snug font-[650] break-words text-fg">{chrome.name}</strong>
              {chrome.status ? <StatusBadge status={chrome.status} label={chrome.statusLabel} /> : null}
            </div>
            <nav aria-label={t('shell.resourceNav', { name: chrome.name })}>
              <ResourceGroups groups={menu.groups} pathname={pathname} collapsed={collapsed} />
            </nav>
          </>
        ) : (
          <>
            <nav aria-label={t('shell.mainNav')} className="mb-3">
              <ul className="flex flex-col gap-0.5">
                {rows(daily)}
                <li>
                  <button
                    type="button"
                    aria-expanded={showMore}
                    aria-label={collapsed ? t(showMore ? 'shell.less' : 'shell.more') : undefined}
                    disabled={inMore}
                    onClick={() => setMoreOpen(!moreOpen)}
                    className={cn(NAV_ROW, 'w-full text-fg-dim enabled:hover:text-fg disabled:text-fg-faint', collapsed && 'justify-center px-0')}
                  >
                    <span className="nx-tile">
                      <Ellipsis />
                    </span>
                    {collapsed ? null : t(showMore ? 'shell.less' : 'shell.more')}
                  </button>
                </li>
                {showMore ? rows(MORE) : null}
              </ul>
            </nav>
            <nav aria-label={t('shell.orgNav')} className="mt-auto">
              <ul className="flex flex-col gap-0.5">{rows(ORGANIZATION)}</ul>
            </nav>
          </>
        )}
      </SidebarContent>

      <SidebarFooter className="border-t border-[var(--nx-sidebar-edge)] px-3 py-2.5">
        <Account user={user} onSignOut={onSignOut} cpVersion={cpVersion} dark={dark} onThemeChange={onThemeChange} />
      </SidebarFooter>
    </Sidebar>
  )
}

/** Everything personal is here, at the bottom of the menu, on every page. */
function Account({
  user,
  onSignOut,
  cpVersion,
  dark,
  onThemeChange,
}: {
  user: SessionUser
  onSignOut: () => void
  cpVersion: string
  dark: boolean
  onThemeChange: (dark: boolean) => void
}) {
  const { t, locale, setLocale } = useLocale()
  const navigate = useNavigate()
  const name = user.name || user.email
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          aria-label={t('shell.account', { name })}
          className="flex h-12 w-full min-w-0 items-center gap-2.5 rounded-lg px-2 text-left hover:bg-accent data-[state=open]:bg-accent group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0"
        >
          <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-accent text-xs font-[650] text-brand-text">
            {initials(user)}
          </span>
          <span className="flex min-w-0 flex-1 flex-col leading-tight group-data-[collapsible=icon]:hidden">
            <span className="truncate text-sm font-[600] text-fg">{name}</span>
            <span className="truncate text-xs text-fg-faint">{t(roleKey(user.role))}</span>
          </span>
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="start" className="w-60">
        <DropdownMenuItem onSelect={() => navigate('/access')}>
          <CircleUserRound aria-hidden />
          {t('shell.myAccount')}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onThemeChange(!dark)}>
          {dark ? <Sun aria-hidden /> : <Moon aria-hidden />}
          {t(dark ? 'shell.useLight' : 'shell.useDark')}
        </DropdownMenuItem>
        <DropdownMenuItem lang={locale === 'es' ? 'en' : 'es'} onSelect={() => setLocale(locale === 'es' ? 'en' : 'es')}>
          <Languages aria-hidden />
          {t('shell.otherLanguage')}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={onSignOut}>
          <LogOut aria-hidden />
          {t('nav.signOut')}
        </DropdownMenuItem>
        {cpVersion ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuLabel className="text-xs font-normal text-fg-faint">Norix {cpVersion}</DropdownMenuLabel>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

const MAC = /Mac|iPhone|iPad/.test(navigator.userAgent)

function SearchEntry({ collapsed, onOpen, label }: { collapsed: boolean; onOpen: () => void; label: string }) {
  if (collapsed) {
    return (
      <Tooltip>
        <TooltipTrigger asChild>
          <button type="button" onClick={onOpen} className="nx-nav-item flex h-10 w-full shrink-0 items-center justify-center rounded-lg" aria-label={label}>
            <span className="nx-tile">
              <Search />
            </span>
          </button>
        </TooltipTrigger>
        <TooltipContent side="right">{label}</TooltipContent>
      </Tooltip>
    )
  }
  return (
    <button
      type="button"
      onClick={onOpen}
      aria-keyshortcuts="Control+K Meta+K"
      className="flex h-10 w-full shrink-0 items-center gap-2.5 rounded-lg border border-[var(--nx-control-border)] bg-background px-3 text-sm text-fg-faint transition-colors hover:text-fg"
    >
      <Search className="size-[18px]" aria-hidden />
      <span className="flex-1 text-left">{label}</span>
      <kbd className="hidden font-sans text-xs md:inline" aria-hidden>
        {MAC ? '⌘K' : 'Ctrl K'}
      </kbd>
    </button>
  )
}

const NAV_ROW = 'nx-nav-item flex min-h-10 items-center gap-2 rounded-lg pr-3 pl-1.5 text-left text-sm'

function isActive(pathname: string, to: string, end?: boolean) {
  const base = to.split('?')[0]
  return end ? pathname === base : pathname === base || pathname.startsWith(`${base}/`)
}

function NavRow({
  to,
  end,
  label,
  icon: Icon,
  badge,
  bad,
  collapsed,
  pathname,
}: {
  to: string
  end?: boolean
  label: string
  icon: LucideIcon
  badge?: React.ReactNode
  bad?: boolean
  collapsed: boolean
  pathname: string
}) {
  const active = isActive(pathname, to, end)
  const link = (
    <NavLink
      to={to}
      end={end}
      aria-current={active ? 'page' : undefined}
      className={cn(
        NAV_ROW,
        active ? 'text-fg' : 'text-fg-dim hover:text-fg',
        collapsed && 'justify-center px-0',
      )}
    >
      <span className="nx-tile">
        <Icon />
      </span>
      <span className={cn('min-w-0 flex-1 py-1 leading-tight', collapsed && 'sr-only')}>{label}</span>
      {badge && !collapsed ? (
        <span className={cn('shrink-0 text-xs font-normal', bad ? 'font-[650] text-err' : 'text-fg-faint')}>
          {badge}
        </span>
      ) : null}
    </NavLink>
  )
  if (!collapsed) return link
  return (
    <Tooltip>
      <TooltipTrigger asChild>{link}</TooltipTrigger>
      <TooltipContent side="right">
        {label}
        {typeof badge === 'string' ? `: ${badge}` : null}
      </TooltipContent>
    </Tooltip>
  )
}

function ResourceGroups({
  groups,
  pathname,
  collapsed,
}: {
  groups: ResourceMenuGroup[]
  pathname: string
  collapsed: boolean
}) {
  return (
    <>
      {groups.map((group, index) => (
        <div
          key={group.label ?? `r${index}`}
          className={cn(index > 0 && 'mt-4 border-t border-[var(--nx-divider)] pt-4')}
        >
          {group.label ? (
            <div className="px-3 pb-1.5 text-xs font-[600] text-fg-faint group-data-[collapsible=icon]:sr-only">
              {group.label}
            </div>
          ) : null}
          <ul className="flex flex-col gap-0.5">
            {group.items.map((item, itemIndex) => (
              <li key={item.to}>
                <NavRow
                  to={item.to}
                  end={item.end ?? (index === 0 && itemIndex === 0)}
                  label={item.label}
                  icon={item.icon}
                  badge={item.badge}
                  collapsed={collapsed}
                  pathname={pathname}
                />
                {item.children?.length && !collapsed && isActive(pathname, item.to, item.end ?? (index === 0 && itemIndex === 0)) ? (
                  <ul className="mt-0.5 mb-1 ml-[19px] flex flex-col border-l border-[var(--nx-divider)] pl-3">
                    {item.children.map((child) => (
                      <li key={child.to}>
                        <a
                          href={child.to}
                          className="flex min-h-8 items-center rounded-lg px-3 text-xs text-fg-dim hover:bg-accent hover:text-fg"
                        >
                          {child.label}
                        </a>
                      </li>
                    ))}
                  </ul>
                ) : null}
              </li>
            ))}
          </ul>
        </div>
      ))}
    </>
  )
}
