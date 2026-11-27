import { useEffect, useState } from 'react'
import { NavLink, useLocation, useNavigate } from 'react-router-dom'
import {
  Bell,
  Box,
  Boxes,
  ChevronLeft,
  ChevronRight,
  ChevronsUpDown,
  Database,
  DatabaseBackup,
  FolderKanban,
  GitPullRequest,
  Globe,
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
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import type { SessionUser } from '../auth/services/session'
import { useLocale, type MessageKey } from '../../shared/i18n'
import { useActiveResourceChrome, type ResourceMenuGroup } from './resource-chrome'

type NavItem = {
  to: string
  labelKey: MessageKey
  icon: LucideIcon
  end?: boolean
  badge?: string
  badgeLabel?: string
}

type NavGroup = { labelKey?: MessageKey; items: NavItem[] }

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
  nodesOnline,
  nodesTotal,
  dark,
  onThemeChange,
  onOpenSearch,
}: {
  user: SessionUser
  onSignOut: () => void
  cpVersion: string
  nodesOnline: number
  nodesTotal: number
  dark: boolean
  onThemeChange: (dark: boolean) => void
  onOpenSearch: () => void
}) {
  const { t, locale, setLocale } = useLocale()
  const location = useLocation()
  const navigate = useNavigate()
  const { state, toggleSidebar, isMobile, setOpenMobile } = useSidebar()
  const collapsed = state === 'collapsed' && !isMobile
  const chrome = useActiveResourceChrome()
  const [showMain, setShowMain] = useState(false)

  // A new resource opens its own menu again (Coolify: resource menu replaces main menu).
  useEffect(() => {
    setShowMain(false)
  }, [chrome?.id])

  // Close the mobile drawer after navigating.
  useEffect(() => {
    if (isMobile) setOpenMobile(false)
  }, [location.pathname, isMobile, setOpenMobile])

  const groups: NavGroup[] = [
    {
      items: [
        { to: '/overview', labelKey: 'shell.dashboard', icon: LayoutDashboard, end: true },
        { to: '/projects', labelKey: 'nav.projects', icon: FolderKanban },
      ],
    },
    {
      labelKey: 'shell.group.infrastructure',
      items: [
        {
          to: '/nodes',
          labelKey: 'shell.nodes',
          icon: Server,
          badge: nodesTotal > 0 ? `${nodesOnline}/${nodesTotal}` : undefined,
          badgeLabel: t('shell.nodesOnlineShort', { online: nodesOnline, total: nodesTotal }),
        },
        { to: '/network', labelKey: 'nav.networks', icon: Network },
        { to: '/domains', labelKey: 'nav.domains', icon: Globe },
      ],
    },
    {
      labelKey: 'shell.group.data',
      items: [
        { to: '/databases', labelKey: 'nav.databases', icon: Database },
        { to: '/ops', labelKey: 'nav.backups', icon: DatabaseBackup },
      ],
    },
    {
      labelKey: 'shell.group.platform',
      items: [
        { to: '/app-templates', labelKey: 'shell.services', icon: LayoutTemplate },
        { to: '/previews', labelKey: 'nav.previews', icon: GitPullRequest },
        { to: '/sandboxes', labelKey: 'nav.sandboxes', icon: Boxes },
        { to: '/wasm', labelKey: 'nav.runtimes', icon: Box },
      ],
    },
    {
      labelKey: 'shell.group.observe',
      items: [{ to: '/observability', labelKey: 'nav.observability', icon: LineChart }],
    },
    {
      labelKey: 'shell.group.organization',
      items: [
        { to: '/access', labelKey: 'shell.teamAccess', icon: Users },
        { to: '/settings/notifications', labelKey: 'shell.notifications', icon: Bell },
      ],
    },
  ]

  const resourceMenu = chrome?.menu
  const showResource = Boolean(resourceMenu) && !showMain

  return (
    <Sidebar collapsible="icon" variant="sidebar" className="border-r-[var(--nx-sidebar-edge)]">
      <SidebarHeader className="h-12 flex-row items-center gap-2 border-b border-[var(--nx-sidebar-edge)] px-4 py-0 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0">
        <NavLink
          to="/overview"
          className="flex min-w-0 items-center gap-2 rounded-md text-fg"
          aria-label="Norix"
        >
          <NorixMark className="size-5 shrink-0 text-brand-text" />
          <span className="text-[15px] font-semibold tracking-tight group-data-[collapsible=icon]:hidden">norix</span>
          {cpVersion ? (
            <span
              className="truncate text-[10.5px] font-medium text-fg-faint group-data-[collapsible=icon]:hidden"
              title="Control plane"
            >
              {cpVersion}
            </span>
          ) : null}
        </NavLink>
      </SidebarHeader>

      <SidebarContent className="gap-0 px-3 pt-4 pb-3 [background:linear-gradient(180deg,var(--nx-brand-wash),transparent_45%)]">
        <SearchEntry collapsed={collapsed} onOpen={onOpenSearch} label={t('shell.searchPlaceholder')} />

        {showResource && resourceMenu && chrome ? (
          <nav aria-label={t('shell.resourceNav', { name: chrome.name })} className="mt-2">
            <button
              type="button"
              onClick={() => setShowMain(true)}
              aria-label={t('shell.back', { label: resourceMenu.backLabel ?? t('shell.dashboard') })}
              className="relative mb-1 flex h-9 w-full items-center justify-center rounded-md text-[13px] font-medium text-fg hover:bg-hover"
            >
              <ChevronLeft className="absolute left-2 size-3.5 text-fg-dim" aria-hidden />
              <span className="truncate px-6 group-data-[collapsible=icon]:sr-only">{resourceMenu.backLabel ?? t('shell.dashboard')}</span>
            </button>
            <ResourceGroups groups={resourceMenu.groups} pathname={location.pathname} collapsed={collapsed} />
          </nav>
        ) : (
          <nav aria-label={t('shell.mainNav')} className="mt-2">
            {resourceMenu && chrome ? (
              <button
                type="button"
                onClick={() => setShowMain(false)}
                aria-label={t('shell.openResourceMenu', { name: chrome.name })}
                className="relative mb-2 flex h-9 w-full items-center justify-center rounded-md bg-hover text-[13px] font-medium text-fg ring-1 ring-[var(--nx-divider)] hover:bg-[var(--nx-brand-wash)] group-data-[collapsible=icon]:bg-transparent group-data-[collapsible=icon]:ring-0"
              >
                <span className="truncate px-6 group-data-[collapsible=icon]:sr-only">{chrome.name}</span>
                <ChevronRight className="absolute right-2 size-3.5 shrink-0 text-fg-dim group-data-[collapsible=icon]:static" aria-hidden />
              </button>
            ) : null}
            {groups.map((group, index) => (
              <div
                key={group.labelKey ?? `g${index}`}
                className={cn(index > 0 && 'mt-4 border-t border-[var(--nx-divider)] pt-4 group-data-[collapsible=icon]:mt-3 group-data-[collapsible=icon]:pt-3')}
              >
                {group.labelKey ? (
                  <div className="px-2 pb-2 text-[10.5px] font-medium tracking-wide text-fg-faint uppercase group-data-[collapsible=icon]:sr-only">
                    {t(group.labelKey)}
                  </div>
                ) : null}
                <ul className="flex flex-col gap-0.5">
                  {group.items.map((item) => (
                    <li key={item.to}>
                      <NavRow
                        to={item.to}
                        end={item.end}
                        label={t(item.labelKey)}
                        icon={item.icon}
                        badge={item.badge}
                        badgeLabel={item.badgeLabel}
                        collapsed={collapsed}
                        pathname={location.pathname}
                      />
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </nav>
        )}
      </SidebarContent>

      <SidebarFooter className="flex-row items-center gap-1 border-t border-[var(--nx-sidebar-edge)] p-2 group-data-[collapsible=icon]:flex-col">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              className="flex h-11 min-w-0 flex-1 items-center gap-2.5 rounded-lg px-1.5 text-left ring-1 ring-[var(--nx-divider)] hover:bg-hover group-data-[collapsible=icon]:ring-0 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0"
            >
              <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-[var(--nx-brand-wash)] text-[11px] font-semibold text-brand-text ring-1 ring-[var(--nx-sidebar-edge)]">
                {initials(user)}
              </span>
              <span className="flex min-w-0 flex-1 flex-col group-data-[collapsible=icon]:hidden">
                <span className="truncate text-[13px] font-medium text-fg">{user.name || user.email}</span>
                <span className="truncate text-[11px] text-fg-faint">{t(roleKey(user.role))}</span>
              </span>
              <ChevronsUpDown className="size-3.5 shrink-0 text-fg-faint group-data-[collapsible=icon]:hidden" aria-hidden />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent side={isMobile ? 'top' : 'right'} align="end" className="w-60">
            <DropdownMenuLabel className="font-normal">
              <span className="block text-xs text-fg-faint">{t('shell.signedInAs')}</span>
              <span className="block truncate text-sm font-medium">{user.email || user.name}</span>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => navigate('/access')}>
              <Users aria-hidden />
              {t('shell.teamAccess')}
            </DropdownMenuItem>
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                {dark ? <Moon aria-hidden /> : <Sun aria-hidden />}
                {t('shell.theme')}
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                <DropdownMenuRadioGroup value={dark ? 'dark' : 'light'} onValueChange={(v) => onThemeChange(v === 'dark')}>
                  <DropdownMenuRadioItem value="dark">{t('shell.themeDark')}</DropdownMenuRadioItem>
                  <DropdownMenuRadioItem value="light">{t('shell.themeLight')}</DropdownMenuRadioItem>
                </DropdownMenuRadioGroup>
              </DropdownMenuSubContent>
            </DropdownMenuSub>
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <Globe aria-hidden />
                {t('shell.language')}
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                <DropdownMenuRadioGroup value={locale} onValueChange={(v) => setLocale(v === 'es' ? 'es' : 'en')}>
                  <DropdownMenuRadioItem value="en">{t('lang.en')}</DropdownMenuRadioItem>
                  <DropdownMenuRadioItem value="es">{t('lang.es')}</DropdownMenuRadioItem>
                </DropdownMenuRadioGroup>
              </DropdownMenuSubContent>
            </DropdownMenuSub>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" onSelect={onSignOut}>
              <LogOut aria-hidden />
              {t('nav.signOut')}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        {!isMobile ? (
          <button
            type="button"
            onClick={toggleSidebar}
            className="flex size-9 shrink-0 items-center justify-center rounded-md text-fg-faint hover:bg-hover hover:text-fg"
            aria-label={collapsed ? t('shell.expand') : t('shell.collapse')}
            title={`${collapsed ? t('shell.expand') : t('shell.collapse')} (Ctrl/⌘+B)`}
          >
            {collapsed ? <PanelLeftOpen className="size-4" aria-hidden /> : <PanelLeftClose className="size-4" aria-hidden />}
          </button>
        ) : null}
      </SidebarFooter>
    </Sidebar>
  )
}

function SearchEntry({ collapsed, onOpen, label }: { collapsed: boolean; onOpen: () => void; label: string }) {
  if (collapsed) {
    return (
      <Tooltip>
        <TooltipTrigger asChild>
          <button type="button" onClick={onOpen} className="nx-nav-item flex h-[38px] w-full items-center justify-center" aria-label={label}>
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
      className="flex h-8 w-full items-center gap-2 rounded-lg border border-[var(--nx-control-border)] bg-[var(--nx-control)] px-2.5 text-[13px] text-fg-faint transition-colors hover:text-fg"
    >
      <Search className="size-3.5" aria-hidden />
      <span className="flex-1 text-left">{label}</span>
      <kbd className="nx-kbd">⌘K</kbd>
    </button>
  )
}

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
  badgeLabel,
  collapsed,
  pathname,
}: {
  to: string
  end?: boolean
  label: string
  icon: LucideIcon
  badge?: React.ReactNode
  badgeLabel?: string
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
        'nx-nav-item flex h-[38px] items-center gap-3 rounded-md pr-2 pl-1 text-[13px] font-medium transition-colors',
        active ? 'text-fg' : 'text-fg-dim hover:text-fg',
        collapsed && 'justify-center px-0',
      )}
    >
      <span className="nx-tile">
        <Icon />
      </span>
      <span className={cn('flex-1 truncate', collapsed && 'sr-only')}>{label}</span>
      {badge && !collapsed ? (
        <span className="text-[11px] font-medium text-fg-faint tabular-nums" aria-label={badgeLabel} title={badgeLabel}>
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
        {badgeLabel ? ` · ${badgeLabel}` : ''}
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
            <div className="px-2 pb-2 text-[10.5px] font-medium tracking-wide text-fg-faint uppercase group-data-[collapsible=icon]:sr-only">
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
                          className="flex h-7 items-center rounded-md px-2 text-[12.5px] text-fg-dim hover:bg-hover hover:text-fg"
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
