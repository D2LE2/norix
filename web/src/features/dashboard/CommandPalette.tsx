import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  AppWindow,
  Box,
  Boxes,
  Database,
  DatabaseBackup,
  FolderKanban,
  GitPullRequest,
  Globe,
  LayoutDashboard,
  LineChart,
  Network,
  Server,
  Users,
} from 'lucide-react'
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
} from '@/components/ui/command'
import { useLocale } from '../../shared/i18n'
import { listNodes } from '../nodes/services/nodes-api'
import { listProjects, listWorkloads } from '../projects/services/projects-api'
import type { Project, Workload } from '../../gen/v1/workload_pb'
import type { Node } from '../../gen/v1/agent_pb'

const ROUTES = [
  { to: '/overview', labelKey: 'nav.overview' as const, icon: LayoutDashboard },
  { to: '/projects', labelKey: 'nav.projects' as const, icon: FolderKanban },
  { to: '/ops', labelKey: 'nav.backups' as const, icon: DatabaseBackup },
  { to: '/nodes', labelKey: 'nav.nodes' as const, icon: Server },
  { to: '/databases', labelKey: 'nav.databases' as const, icon: Database },
  { to: '/domains', labelKey: 'nav.domains' as const, icon: Globe },
  { to: '/network', labelKey: 'nav.networks' as const, icon: Network },
  { to: '/sandboxes', labelKey: 'nav.sandboxes' as const, icon: Boxes },
  { to: '/previews', labelKey: 'nav.previews' as const, icon: GitPullRequest },
  { to: '/wasm', labelKey: 'nav.runtimes' as const, icon: Box },
  { to: '/observability', labelKey: 'nav.observability' as const, icon: LineChart },
  { to: '/teams', labelKey: 'nav.access' as const, icon: Users },
  { to: '/app-templates', labelKey: 'nav.appTemplates' as const, icon: Boxes },
]

type Props = {
  open?: boolean
  onOpenChange?: (open: boolean) => void
}

export function CommandPalette({ open: openProp, onOpenChange }: Props = {}) {
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false)
  const open = openProp ?? uncontrolledOpen
  const setOpen = onOpenChange ?? setUncontrolledOpen
  const navigate = useNavigate()
  const { t } = useLocale()
  const [projects, setProjects] = useState<Project[]>([])
  const [workloads, setWorkloads] = useState<Workload[]>([])
  const [nodes, setNodes] = useState<Node[]>([])
  const [loadingResources, setLoadingResources] = useState(false)

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        setOpen(!open)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, setOpen])

  useEffect(() => {
    if (!open) return
    let cancelled = false
    setLoadingResources(true)
    void (async () => {
      try {
        const [projectItems, nodeItems] = await Promise.all([listProjects(), listNodes()])
        if (cancelled) return
        setProjects(projectItems)
        setNodes(nodeItems)
        const appLists = await Promise.all(
          projectItems.slice(0, 40).map(async (project) => {
            try {
              const apps = await listWorkloads(project.id)
              return apps.map((app) => ({ ...app, projectId: project.id }))
            } catch {
              return [] as Workload[]
            }
          }),
        )
        if (cancelled) return
        setWorkloads(appLists.flat())
      } catch {
        /* ignore — palette still shows static routes */
      } finally {
        if (!cancelled) setLoadingResources(false)
      }
    })()
    return () => {
      cancelled = true
    }
  }, [open])

  function go(to: string) {
    setOpen(false)
    navigate(to)
  }

  return (
    <CommandDialog open={open} onOpenChange={setOpen} title={t('command.title')} description={t('command.description')}>
      <CommandInput placeholder={t('command.placeholder')} />
      <CommandList>
        <CommandEmpty>{loadingResources ? t('command.loading') : t('command.empty')}</CommandEmpty>
        <CommandGroup heading={t('command.navigate')}>
          {ROUTES.map((route) => {
            const Icon = route.icon
            return (
              <CommandItem
                key={route.to}
                value={`${t(route.labelKey)} ${route.to}`}
                onSelect={() => go(route.to)}
              >
                <Icon />
                {t(route.labelKey)}
              </CommandItem>
            )
          })}
        </CommandGroup>
        {projects.length > 0 ? (
          <>
            <CommandSeparator />
            <CommandGroup heading={t('command.projects')}>
              {projects.slice(0, 25).map((project) => (
                <CommandItem
                  key={project.id}
                  value={`project ${project.name} ${project.id}`}
                  onSelect={() => go(`/projects/${project.id}`)}
                >
                  <FolderKanban />
                  {project.name}
                </CommandItem>
              ))}
            </CommandGroup>
          </>
        ) : null}
        {workloads.length > 0 ? (
          <>
            <CommandSeparator />
            <CommandGroup heading={t('command.apps')}>
              {workloads.slice(0, 40).map((app) => (
                <CommandItem
                  key={app.id}
                  value={`app ${app.name} ${app.id} ${app.projectId}`}
                  onSelect={() => go(`/projects/${app.projectId}/workloads/${app.id}`)}
                >
                  <AppWindow />
                  {app.name}
                </CommandItem>
              ))}
            </CommandGroup>
          </>
        ) : null}
        {nodes.length > 0 ? (
          <>
            <CommandSeparator />
            <CommandGroup heading={t('command.nodes')}>
              {nodes.slice(0, 25).map((node) => (
                <CommandItem
                  key={node.id}
                  value={`node ${node.name} ${node.id} ${node.zone}`}
                  onSelect={() => go(`/nodes/${node.id}`)}
                >
                  <Server />
                  {node.name || node.id.slice(0, 8)}
                  {node.status ? ` · ${node.status}` : ''}
                </CommandItem>
              ))}
            </CommandGroup>
          </>
        ) : null}
        <CommandSeparator />
        <CommandGroup heading={t('command.actions')}>
          <CommandItem value="new project" onSelect={() => go('/projects')}>
            <FolderKanban />
            {t('nav.newApp')}
          </CommandItem>
          <CommandItem value="app templates" onSelect={() => go('/app-templates')}>
            <Boxes />
            {t('nav.appTemplates')}
          </CommandItem>
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  )
}
