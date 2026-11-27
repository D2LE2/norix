import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import {
  ArrowRight,
  Box,
  Boxes,
  Database,
  FileCode2,
  Filter,
  GitBranch,
  LayoutTemplate,
  Loader2Icon,
  RefreshCw,
  Search,
  type LucideIcon,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from 'cn'
import { PageHeader } from '../../shared/ui/PageHeader'
import { LayerCard, CardToolbar } from '../../shared/ui/LayerCard'
import { useLocale, type MessageKey } from '../../shared/i18n'
import { listProjects } from '../projects/services/projects-api'

type Category = 'all' | 'applications' | 'databases' | 'services'

type ChooserOption = {
  id: string
  category: Exclude<Category, 'all'>
  titleKey: MessageKey
  kindKey: MessageKey
  descKey: MessageKey
  icon: LucideIcon
  to: (projectId: string) => string
}

const OPTIONS: ChooserOption[] = [
  {
    id: 'public-git',
    category: 'applications',
    titleKey: 'resources.choose.publicGit',
    kindKey: 'resources.choose.publicGitKind',
    descKey: 'resources.choose.publicGitDesc',
    icon: GitBranch,
    to: (id) => `/projects/${id}/new/application?source=git`,
  },
  {
    id: 'private-git',
    category: 'applications',
    titleKey: 'resources.choose.privateGit',
    kindKey: 'resources.choose.privateGitKind',
    descKey: 'resources.choose.privateGitDesc',
    icon: GitBranch,
    to: (id) => `/projects/${id}/new/application?source=git`,
  },
  {
    id: 'dockerfile',
    category: 'applications',
    titleKey: 'resources.choose.dockerfile',
    kindKey: 'resources.choose.dockerfileKind',
    descKey: 'resources.choose.dockerfileDesc',
    icon: FileCode2,
    to: (id) => `/projects/${id}/new/application?source=git&dockerfile=1`,
  },
  {
    id: 'compose',
    category: 'applications',
    titleKey: 'resources.choose.compose',
    kindKey: 'resources.choose.composeKind',
    descKey: 'resources.choose.composeDesc',
    icon: Boxes,
    to: (id) => `/projects/${id}/new/application?source=compose`,
  },
  {
    id: 'image',
    category: 'applications',
    titleKey: 'resources.choose.image',
    kindKey: 'resources.choose.imageKind',
    descKey: 'resources.choose.imageDesc',
    icon: Box,
    to: (id) => `/projects/${id}/new/application?source=image`,
  },
  {
    id: 'postgres',
    category: 'databases',
    titleKey: 'resources.choose.postgres',
    kindKey: 'resources.choose.section.databases',
    descKey: 'resources.choose.postgresDesc',
    icon: Database,
    to: () => '/databases',
  },
  {
    id: 'mysql',
    category: 'databases',
    titleKey: 'resources.choose.mysql',
    kindKey: 'resources.choose.section.databases',
    descKey: 'resources.choose.mysqlDesc',
    icon: Database,
    to: () => '/databases',
  },
  {
    id: 'redis',
    category: 'databases',
    titleKey: 'resources.choose.redis',
    kindKey: 'resources.choose.section.databases',
    descKey: 'resources.choose.redisDesc',
    icon: Database,
    to: () => '/databases',
  },
  {
    id: 'mongo',
    category: 'databases',
    titleKey: 'resources.choose.mongo',
    kindKey: 'resources.choose.section.databases',
    descKey: 'resources.choose.mongoDesc',
    icon: Database,
    to: () => '/databases',
  },
  {
    id: 'templates',
    category: 'services',
    titleKey: 'resources.choose.templates',
    kindKey: 'resources.choose.templatesKind',
    descKey: 'resources.choose.templatesDesc',
    icon: LayoutTemplate,
    to: () => '/app-templates',
  },
]

const SECTIONS: { id: Exclude<Category, 'all'>; titleKey: MessageKey }[] = [
  { id: 'applications', titleKey: 'resources.choose.section.applications' },
  { id: 'databases', titleKey: 'resources.choose.section.databases' },
  { id: 'services', titleKey: 'resources.choose.section.services' },
]

function OptionRow({
  option,
  projectId,
}: {
  option: ChooserOption
  projectId: string
}) {
  const { t } = useLocale()
  const Icon = option.icon
  const title = t(option.titleKey)
  const kind = t(option.kindKey)
  const desc = t(option.descKey)
  return (
    <li className="border-b border-[var(--nx-divider)] last:border-b-0">
      <Link
        to={option.to(projectId)}
        className={cn(
          'flex flex-col gap-3 px-4 py-3.5 sm:flex-row sm:items-center sm:gap-4',
          'hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset',
        )}
        aria-label={`${title}. ${desc}`}
      >
        <span className="nx-tile !size-10 shrink-0 [&_svg]:!size-4" aria-hidden>
          <Icon />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block text-[14px] font-semibold text-fg">{title}</span>
          <span className="mt-0.5 block text-[12px] text-fg-faint">{kind}</span>
          <span className="mt-1 block text-[13px] leading-5 text-fg-dim">{desc}</span>
        </span>
        <span className="inline-flex h-8 shrink-0 items-center gap-1.5 self-start rounded-lg border border-[var(--nx-brand-edge)] px-3 text-[13px] font-medium text-brand-text sm:self-center">
          {t('resources.choose.configure')}
          <ArrowRight className="size-3.5" aria-hidden />
        </span>
      </Link>
    </li>
  )
}

/** Coolify-style project-scoped resource chooser (full page, not a modal). */
export function ProjectNewResourcePage() {
  const { t } = useLocale()
  const { projectId = '' } = useParams()
  const navigate = useNavigate()
  const [query, setQuery] = useState('')
  const [category, setCategory] = useState<Category>('all')
  const [projectName, setProjectName] = useState('')
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setLoading(true)
      try {
        const projects = await listProjects()
        if (cancelled) return
        setProjectName(projects.find((p) => p.id === projectId)?.name || '')
      } catch {
        if (!cancelled) setProjectName('')
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    return () => {
      cancelled = true
    }
  }, [projectId])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return OPTIONS.filter((option) => {
      if (category !== 'all' && option.category !== category) return false
      if (!q) return true
      const hay = `${t(option.titleKey)} ${t(option.kindKey)} ${t(option.descKey)}`.toLowerCase()
      return hay.includes(q)
    })
  }, [category, query, t])

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t('resources.choose.title')}
        description={
          loading ? (
            <span className="inline-flex items-center gap-2">
              <Loader2Icon className="size-3.5 animate-spin" aria-hidden />
              {t('ui.loading')}
            </span>
          ) : (
            projectName || projectId
          )
        }
        actions={
          <Button type="button" variant="outline" size="sm" onClick={() => navigate(`/projects/${projectId}`)}>
            {t('resources.choose.backProject')}
          </Button>
        }
      />

      <LayerCard flush>
        <CardToolbar>
          <label className="relative min-w-0 flex-1">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-fg-faint" aria-hidden />
            <Input
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder={t('resources.choose.search')}
              className="h-8 pl-8"
              aria-label={t('resources.choose.search')}
            />
          </label>
          <Button type="button" variant="outline" size="sm" className="gap-1.5" disabled>
            <Filter className="size-3.5" aria-hidden />
            {t('resources.choose.filter')}
          </Button>
          <select
            className="h-8 rounded-lg border border-input bg-transparent px-2 text-[13px]"
            value={category}
            onChange={(event) => setCategory(event.target.value as Category)}
            aria-label={t('resources.choose.allCategories')}
          >
            <option value="all">{t('resources.choose.allCategories')}</option>
            {SECTIONS.map((section) => (
              <option key={section.id} value={section.id}>
                {t(section.titleKey)}
              </option>
            ))}
          </select>
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            aria-label={t('resources.choose.reload')}
            onClick={() => window.location.reload()}
          >
            <RefreshCw className="size-3.5" aria-hidden />
          </Button>
        </CardToolbar>
      </LayerCard>

      {filtered.length === 0 ? (
        <p className="text-[13px] text-fg-faint">{t('resources.choose.noMatches', { query })}</p>
      ) : (
        SECTIONS.map((section) => {
          const items = filtered.filter((option) => option.category === section.id)
          if (items.length === 0) return null
          return (
            <LayerCard key={section.id} title={t(section.titleKey)} flush>
              <ul role="list">
                {items.map((option) => (
                  <OptionRow key={option.id} option={option} projectId={projectId} />
                ))}
              </ul>
            </LayerCard>
          )
        })
      )}
    </div>
  )
}
