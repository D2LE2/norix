import { NavLink, useLocation } from 'react-router-dom'
import {
  Box,
  Boxes,
  Database,
  FolderKanban,
  GitPullRequest,
  Globe,
  LayoutDashboard,
  LayoutTemplate,
  LineChart,
  Network,
  DatabaseBackup,
  Server,
  Bell,
  Users,
} from 'lucide-react'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
  SidebarSeparator,
} from '@/components/ui/sidebar'
import { useLocale } from '../../shared/i18n'
import type { MessageKey } from '../../shared/i18n'

type NavItemDef = {
  to: string
  labelKey: MessageKey
  icon: typeof LayoutDashboard
  end?: boolean
  badge?: string
  /** Accessible hint for the badge (e.g. nodes online). */
  badgeTitle?: string
}

export function AppSidebar({
  org,
  cpVersion,
  projectCount,
  nodesOnline,
  nodesTotal,
}: {
  org: string
  cpVersion: string
  projectCount: number
  nodesOnline: number
  nodesTotal: number
}) {
  const { t } = useLocale()
  const location = useLocation()
  const capacityPct = nodesTotal > 0 ? Math.round((nodesOnline / nodesTotal) * 100) : 0

  const apps: NavItemDef[] = [
    { to: '/overview', labelKey: 'nav.overview', icon: LayoutDashboard, end: true },
    {
      to: '/projects',
      labelKey: 'nav.projects',
      icon: FolderKanban,
      badge: projectCount > 0 ? String(projectCount) : undefined,
    },
    { to: '/app-templates', labelKey: 'nav.appTemplates', icon: LayoutTemplate },
    { to: '/ops', labelKey: 'nav.backups', icon: DatabaseBackup },
  ]

  const infrastructure: NavItemDef[] = [
    {
      to: '/nodes',
      labelKey: 'nav.nodes',
      icon: Server,
      badge: nodesTotal > 0 ? `${nodesOnline}/${nodesTotal}` : undefined,
      badgeTitle: t('nav.nodesOnline', { online: nodesOnline, total: nodesTotal }),
    },
    { to: '/databases', labelKey: 'nav.databases', icon: Database },
    { to: '/domains', labelKey: 'nav.domains', icon: Globe },
    { to: '/network', labelKey: 'nav.networks', icon: Network },
  ]

  const platform: NavItemDef[] = [
    { to: '/sandboxes', labelKey: 'nav.sandboxes', icon: Boxes },
    { to: '/previews', labelKey: 'nav.previews', icon: GitPullRequest },
    { to: '/wasm', labelKey: 'nav.runtimes', icon: Box },
    { to: '/observability', labelKey: 'nav.observability', icon: LineChart },
  ]

  const access: NavItemDef[] = [
    { to: '/teams', labelKey: 'nav.access', icon: Users },
    { to: '/settings/notifications', labelKey: 'nav.settings', icon: Bell },
  ]

  return (
    <Sidebar collapsible="icon" variant="sidebar">
      <SidebarHeader className="gap-3 border-b border-sidebar-border">
        <div className="flex items-center gap-2 px-1 py-1.5 group-data-[collapsible=icon]:justify-center">
          <div
            className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-sidebar-primary text-sm font-semibold text-sidebar-primary-foreground"
            aria-hidden
          >
            N
          </div>
          <div className="flex min-w-0 flex-col group-data-[collapsible=icon]:hidden">
            <span className="truncate text-sm font-semibold tracking-tight">norix</span>
            {cpVersion ? (
              <span className="truncate font-mono text-[10px] text-muted-foreground" title="Control plane /status">
                {cpVersion}
              </span>
            ) : null}
          </div>
        </div>

        <div className="rounded-lg border border-sidebar-border bg-sidebar-accent/40 px-2.5 py-2 group-data-[collapsible=icon]:hidden">
          <div className="text-[10px] font-medium tracking-wide text-muted-foreground uppercase">
            {t('nav.organization')}
          </div>
          <div className="truncate text-sm font-medium">{org}</div>
          <div className="mt-2 flex items-center justify-between text-xs text-muted-foreground">
            <span>{t('nav.plan')}</span>
            <span className="font-medium text-foreground">{capacityPct}%</span>
          </div>
          <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-sidebar-border" aria-hidden>
            <div
              className="h-full rounded-full bg-sidebar-primary transition-[width]"
              style={{ width: `${Math.min(100, Math.max(capacityPct, 4))}%` }}
            />
          </div>
          <div className="mt-1 font-mono text-[10px] text-muted-foreground">
            {t('nav.nodesOnline', { online: nodesOnline, total: nodesTotal || 0 })}
          </div>
        </div>
      </SidebarHeader>

      <SidebarContent>
        <NavGroup title="Apps" items={apps} pathname={location.pathname} tLabel={(k) => t(k)} />
        <NavGroup title="Infrastructure" items={infrastructure} pathname={location.pathname} tLabel={(k) => t(k)} />
        <NavGroup title="Platform" items={platform} pathname={location.pathname} tLabel={(k) => t(k)} />
        <NavGroup title={t('nav.access')} items={access} pathname={location.pathname} tLabel={(k) => t(k)} />
      </SidebarContent>

      <SidebarFooter className="border-t border-sidebar-border">
        <SidebarSeparator className="mx-0" />
        <p className="px-2 py-1 text-[10px] text-muted-foreground group-data-[collapsible=icon]:hidden">
          Ctrl/⌘+B toggles sidebar
        </p>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}

function NavGroup({
  title,
  items,
  pathname,
  tLabel,
}: {
  title: string
  items: NavItemDef[]
  pathname: string
  tLabel: (key: MessageKey) => string
}) {
  return (
    <SidebarGroup>
      <SidebarGroupLabel>{title}</SidebarGroupLabel>
      <SidebarGroupContent>
        <SidebarMenu>
          {items.map((item) => {
            const label = tLabel(item.labelKey)
            const active = item.end
              ? pathname === item.to
              : pathname === item.to || pathname.startsWith(`${item.to}/`)
            const Icon = item.icon
            return (
              <SidebarMenuItem key={item.to + label}>
                <SidebarMenuButton
                  asChild
                  isActive={active}
                  tooltip={label}
                >
                  <NavLink to={item.to} end={item.end}>
                    <Icon />
                    <span>{label}</span>
                  </NavLink>
                </SidebarMenuButton>
                {item.badge ? (
                  <SidebarMenuBadge title={item.badgeTitle || item.badge} aria-label={item.badgeTitle || item.badge}>
                    {item.badge}
                  </SidebarMenuBadge>
                ) : null}
              </SidebarMenuItem>
            )
          })}
        </SidebarMenu>
      </SidebarGroupContent>
    </SidebarGroup>
  )
}
