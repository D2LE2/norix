import { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  AppWindow,
  Bell,
  Box,
  Boxes,
  CalendarClock,
  Database,
  DatabaseBackup,
  FileText,
  FolderGit2,
  FolderKanban,
  GitPullRequest,
  Globe,
  History,
  KeyRound,
  LayoutDashboard,
  LayoutTemplate,
  LineChart,
  Network,
  Plus,
  ScrollText,
  Send,
  Server,
  SquareTerminal,
  Users,
  type LucideIcon,
} from 'lucide-react'
import { Command, CommandDialog, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Button } from '@/components/ui/button'
import { useLocale, type MessageKey } from '../../shared/i18n'
import { StatusBadge } from '../../shared/ui/StatusBadge'
import { listJobs } from '../jobs/services/jobs-api'
import { listManagedDatabases } from '../databases/services/databases-api'
import { ManagedDatabaseEngine } from '../../gen/v1/database_pb'
import { listDomains } from '../domains/services/domains-api'
import { listNodes } from '../nodes/services/nodes-api'
import { shownStatus } from '../projects/lib/idle'
import { listProjects, listWorkloads } from '../projects/services/projects-api'
import { rank } from './find'

type Place = { to: string; name: string; icon: LucideIcon; words?: string; status?: string }
type Group = { kind: MessageKey; places: Place[]; /** Only when something is written. */ deep?: boolean }

const PAGES: { to: string; label: MessageKey; words: MessageKey; icon: LucideIcon }[] = [
  { to: '/new', label: 'find.create', words: 'find.words.create', icon: Plus },
  { to: '/overview', label: 'shell.home', words: 'find.words.overview', icon: LayoutDashboard },
  { to: '/projects', label: 'nav.projects', words: 'find.words.projects', icon: FolderKanban },
  { to: '/nodes', label: 'shell.nodes', words: 'find.words.nodes', icon: Server },
  { to: '/domains', label: 'nav.domains', words: 'find.words.domains', icon: Globe },
  { to: '/databases', label: 'nav.databases', words: 'find.words.databases', icon: Database },
  { to: '/ops', label: 'nav.backups', words: 'find.words.backups', icon: DatabaseBackup },
  { to: '/app-templates', label: 'shell.services', words: 'find.words.services', icon: LayoutTemplate },
  { to: '/previews', label: 'nav.previews', words: 'find.words.previews', icon: GitPullRequest },
  { to: '/sandboxes', label: 'nav.sandboxes', words: 'find.words.sandboxes', icon: Boxes },
  { to: '/wasm', label: 'nav.runtimes', words: 'find.words.runtimes', icon: Box },
  { to: '/network', label: 'nav.networks', words: 'find.words.network', icon: Network },
  { to: '/observability', label: 'nav.observability', words: 'find.words.observability', icon: LineChart },
  { to: '/observability/outside', label: 'find.outside', words: 'find.words.outside', icon: Send },
  { to: '/audit', label: 'nav.audit', words: 'find.words.audit', icon: ScrollText },
  { to: '/repositories', label: 'nav.repositories', words: 'find.words.repositories', icon: FolderGit2 },
  { to: '/access', label: 'shell.teamAccess', words: 'find.words.access', icon: Users },
  { to: '/access/secrets', label: 'find.secrets', words: 'find.words.secrets', icon: KeyRound },
  { to: '/settings/notifications', label: 'shell.notifications', words: 'find.words.notifications', icon: Bell },
]

const SECTIONS: { path: string; label: MessageKey; words: MessageKey; icon: LucideIcon }[] = [
  { path: 'logs', label: 'find.logs', words: 'find.words.logs', icon: FileText },
  { path: 'environment-variables', label: 'find.variables', words: 'find.words.variables', icon: KeyRound },
  { path: 'terminal', label: 'find.terminal', words: 'find.words.terminal', icon: SquareTerminal },
  { path: 'deployments', label: 'find.deployments', words: 'find.words.deployments', icon: History },
]

type Found = {
  projects: Awaited<ReturnType<typeof listProjects>>
  apps: Awaited<ReturnType<typeof listWorkloads>>
  databases: Awaited<ReturnType<typeof listManagedDatabases>>
  jobs: Awaited<ReturnType<typeof listJobs>>
  nodes: Awaited<ReturnType<typeof listNodes>>
  domains: Awaited<ReturnType<typeof listDomains>>
}

const ENGINES: Partial<Record<ManagedDatabaseEngine, string>> = {
  [ManagedDatabaseEngine.POSTGRES]: 'PostgreSQL',
  [ManagedDatabaseEngine.MYSQL]: 'MySQL',
  [ManagedDatabaseEngine.MARIADB]: 'MariaDB',
  [ManagedDatabaseEngine.REDIS]: 'Redis',
}

const NOTHING: Found = { projects: [], apps: [], databases: [], jobs: [], nodes: [], domains: [] }

/** Search (Ctrl K): goes to any application, node, domain or page of the panel. */
export function CommandPalette({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const navigate = useNavigate()
  const { t } = useLocale()
  const [query, setQuery] = useState('')
  const [data, setData] = useState<Found>(NOTHING)
  const [loading, setLoading] = useState(false)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (!open) return
    let cancelled = false
    let missing = false
    // A list that fails does not hide the others.
    const load = async <K extends keyof Found>(key: K, list: Promise<Found[K]>) => {
      try {
        const items = await list
        if (!cancelled) setData((last) => ({ ...last, [key]: items }))
      } catch {
        missing = true
      }
    }
    setQuery('')
    setLoading(true)
    const projects = listProjects()
    const apps = projects.then(async (items) => {
      const lists = await Promise.allSettled(items.map((project) => listWorkloads(project.id)))
      if (lists.some((list) => list.status === 'rejected')) missing = true
      return lists.flatMap((list) => (list.status === 'fulfilled' ? list.value : []))
    })
    void Promise.all([
      load('projects', projects),
      load('apps', apps),
      load('databases', listManagedDatabases()),
      load('jobs', listJobs()),
      load('nodes', listNodes()),
      load('domains', listDomains()),
    ]).then(() => {
      if (cancelled) return
      setLoading(false)
      setFailed(missing)
    })
    return () => {
      cancelled = true
    }
  }, [open])

  const groups = useMemo<Group[]>(() => {
    const app = (id: string, projectId: string) => `/projects/${projectId}/workloads/${id}`
    return [
      {
        kind: 'find.apps',
        places: [
          ...data.apps.map((a) => ({ to: app(a.id, a.projectId), name: a.name, icon: AppWindow, words: `${a.imageOrSource} ${a.gitUrl}`, status: shownStatus(a) })),
          ...data.databases.map((d) => ({ to: `/databases/${d.id}`, name: d.name, icon: Database, words: ENGINES[d.engine], status: d.status })),
          ...data.jobs.map((j) => ({ to: `/projects/${j.projectId}/jobs/${j.id}`, name: j.name, icon: CalendarClock, words: `${t('jobs.kind')} ${j.workloadName}` })),
        ],
      },
      { kind: 'find.projects', places: data.projects.map((p) => ({ to: `/projects/${p.id}`, name: p.name, icon: FolderKanban })) },
      { kind: 'find.nodes', places: data.nodes.map((n) => ({ to: `/nodes/${n.id}`, name: n.name || n.id.slice(0, 8), icon: Server, words: n.zone, status: n.status })) },
      {
        kind: 'find.domains',
        places: data.domains.map((d) => ({ to: `/domains/${d.id}`, name: d.hostname, icon: Globe, words: data.apps.find((a) => a.id === d.workloadId)?.name })),
      },
      {
        kind: 'find.inside',
        deep: true,
        places: data.apps.flatMap((a) =>
          SECTIONS.map((s) => ({ to: `${app(a.id, a.projectId)}/${s.path}`, name: t('find.sectionOf', { section: t(s.label), name: a.name }), icon: s.icon, words: t(s.words) })),
        ),
      },
      { kind: 'find.pages', places: PAGES.map((p) => ({ to: p.to, name: t(p.label), icon: p.icon, words: t(p.words) })) },
    ]
  }, [data, t])

  const shown = useMemo(() => rank(groups, query), [groups, query])
  // The first result is selected again when the results change.
  const first = shown[0]?.places[0]?.to ?? ''
  const [selection, setSelection] = useState({ first: '', to: '' })
  const selected = selection.first === first && selection.to ? selection.to : first

  function go(to: string) {
    onOpenChange(false)
    navigate(to)
  }

  return (
    <CommandDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('find.title')}
      description={t('find.label')}
      className="top-[min(14vh,120px)] gap-0 sm:max-w-[600px]"
    >
      {/* `rank` filters and sorts: cmdk only moves the selection. */}
      <Command shouldFilter={false} value={selected} onValueChange={(to) => setSelection({ first, to })} label={t('find.label')} className="h-auto p-0">
        <div className="flex items-center gap-2 border-b border-[var(--nx-divider)] p-2">
          <div className="min-w-0 flex-1">
            <CommandInput value={query} onValueChange={setQuery} placeholder={t('find.hint')} />
          </div>
          <Button type="button" variant="outline" size="sm" onClick={() => onOpenChange(false)}>
            {t('find.close')}
          </Button>
        </div>
        <CommandList className="max-h-[min(58vh,480px)] px-2 pb-2" label={t('find.title')}>
          {shown.map((group) => (
            <CommandGroup key={group.kind} heading={t(group.kind)}>
              {group.places.map((place) => (
                <CommandItem key={place.to} value={place.to} className="min-h-10 gap-3 px-3 data-selected:bg-accent [&>svg:last-child]:hidden" onSelect={() => go(place.to)}>
                  <place.icon />
                  <span className="min-w-0 break-words">{place.name}</span>
                  {place.status ? <StatusBadge status={place.status} className="ml-auto" /> : null}
                </CommandItem>
              ))}
            </CommandGroup>
          ))}
        </CommandList>
        <p role="status" className="px-(--nx-pad) text-sm text-fg-dim not-empty:py-4">
          {loading ? t('find.loading') : shown.length === 0 ? t('find.none', { query: query.trim() }) : failed ? t('find.failed') : null}
        </p>
      </Command>
    </CommandDialog>
  )
}
