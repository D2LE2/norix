import { useState } from 'react'
import { Link } from 'react-router-dom'
import { AppWindow, CalendarClock, Database, GitBranch, Layers, Search } from 'lucide-react'
import { Input } from '@/components/ui/input'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { appUrl } from '../../../shared/lib/app-url'
import { relativeAge } from '../../../shared/lib/format'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { JOB_STATES } from '../../jobs/lib/job-state'
import { resourcePath, type ProjectResource } from '../services/project-page-api'

/** With fewer resources, the search only takes room. */
const SEARCH_FROM = 8

const TYPES: Record<ProjectResource['kind'], MessageKey> = {
  app: 'resources.list.type.application',
  database: 'project.type.database',
  compose: 'project.type.compose',
  job: 'jobs.kind',
}

export function ResourceIcon({ resource }: { resource: ProjectResource }) {
  if (resource.kind === 'database') return <Database aria-hidden />
  if (resource.kind === 'compose') return <Layers aria-hidden />
  if (resource.kind === 'job') return <CalendarClock aria-hidden />
  return resource.from_git ? <GitBranch aria-hidden /> : <AppWindow aria-hidden />
}

/** Apps, databases and Compose apps of an environment, in one table (#299, #326). */
export function ProjectResources({ projectId, resources }: { projectId: string; resources: ProjectResource[] }) {
  const { t } = useLocale()
  const [query, setQuery] = useState('')
  const wanted = query.trim().toLowerCase()
  const shown = resources.filter((resource) => `${resource.name} ${resource.source}`.toLowerCase().includes(wanted))
  return (
    <div>
      {resources.length >= SEARCH_FROM ? (
        <label className="relative mb-4 block max-w-md">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-fg-faint" aria-hidden />
          <Input className="pl-10" value={query} onChange={(event) => setQuery(event.target.value)} aria-label={t('resources.list.search')} placeholder={t('resources.list.search')} />
        </label>
      ) : null}
      {shown.length === 0 ? (
        <p className="text-sm text-fg-dim" role="status">{t('ui.noMatches', { query })}</p>
      ) : (
        <div className="nx-card">
          <div className="nx-well nx-well--flush">
            <table className="nx-table nx-table--stack">
              <thead>
                <tr>
                  <th scope="col">{t('resources.list.col.resource')}</th>
                  <th scope="col">{t('resources.list.col.type')}</th>
                  <th scope="col">{t('resources.list.col.status')}</th>
                  <th scope="col">{t('resources.list.col.endpoint')}</th>
                  <th scope="col">{t('resources.list.col.node')}</th>
                  <th scope="col">{t('project.lastDeploy')}</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((resource) => (
                  <tr key={`${resource.kind}:${resource.id}`}>
                    <td className="nx-cell-primary">
                      <Link to={resourcePath(projectId, resource)} className="group flex min-w-0 items-center gap-3">
                        <span className="nx-tile border border-[var(--nx-divider)]">
                          <ResourceIcon resource={resource} />
                        </span>
                        <span className="min-w-0 [overflow-wrap:anywhere]">
                          <span className="block group-hover:underline">{resource.name}</span>
                          <span className="block text-xs font-normal text-fg-faint">{resource.source.replace(/^https?:\/\/|\.git$/g, '')}</span>
                        </span>
                      </Link>
                    </td>
                    <td data-label={t('resources.list.col.type')}>
                      {t(TYPES[resource.kind])}
                    </td>
                    <td data-label={t('resources.list.col.status')}>
                      <ResourceState resource={resource} />
                    </td>
                    <td data-label={t('resources.list.col.endpoint')}>
                      <Address resource={resource} />
                    </td>
                    <td data-label={t('resources.list.col.node')} className="[overflow-wrap:anywhere]">{resource.nodes || '—'}</td>
                    <td data-label={t('project.lastDeploy')}>{resource.changed_at ? relativeAge(t, resource.changed_at) : '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  )
}

export function ResourceState({ resource }: { resource: ProjectResource }) {
  const { t } = useLocale()
  const state = resource.kind === 'job' ? JOB_STATES[resource.status] : undefined
  return <StatusBadge status={resource.status} tone={state?.tone} label={state ? t(state.label) : undefined} />
}

function Address({ resource }: { resource: ProjectResource }) {
  const { t } = useLocale()
  if (resource.kind === 'database') return <span className="text-fg-dim">{t('project.onlyYourApps')}</span>
  const url = resource.domain ? `https://${resource.domain}` : appUrl(resource.address)
  if (!url) return <>—</>
  return (
    <a href={url} target="_blank" rel="noreferrer" className="[overflow-wrap:anywhere] underline underline-offset-4">
      {url.replace(/^https?:\/\//, '')}
    </a>
  )
}
