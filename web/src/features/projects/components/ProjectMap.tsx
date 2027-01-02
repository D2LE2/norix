import { useCallback, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Globe } from 'lucide-react'
import '../../../shared/i18n/map'
import { useLocale } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { domainState } from '../../domains/lib/domain-state'
import { listDomainPages, type DomainPage } from '../../domains/services/domain-page-api'
import { opsFetch } from '../../ops/services/ops-api'
import { projectMap, type Connection, type MapApp, type MapDatabase, type MapDomain } from '../lib/project-map'
import { resourcePath, type ProjectResource } from '../services/project-page-api'
import { ResourceIcon, ResourceState } from './ProjectResources'

const REFRESH_MS = 15_000
/** Of a box, and of a box with the space under it, in rem: the map grows with the size of the text. */
const BOX = 4.5
const STEP = 5.5

/** It does not open now, and somebody has to do something. */
const broken = (domain: MapDomain) => !!domain.page && ['err', 'warn'].includes(domainState(domain.page).tone)
const names = (items: { hostname?: string; name?: string }[]) => items.map((item) => item.hostname ?? item.name).join(', ')

/** What depends on what in an environment: its domains, its apps and its databases (#823). It only shows. */
export function ProjectMap({ projectId, resources }: { projectId: string; resources: ProjectResource[] }) {
  const { t, apiError } = useLocale()
  const [found, setFound] = useState<{ domains: DomainPage[]; connections: Connection[] } | null>(null)
  const [error, setError] = useState('')
  const refresh = useCallback(async () => {
    try {
      const [domains, { connections }] = await Promise.all([listDomainPages(), opsFetch<{ connections: Connection[] }>(`/projects/${encodeURIComponent(projectId)}/connections`)])
      setFound({ domains, connections })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [projectId, apiError])
  useRefresh(refresh, REFRESH_MS)

  if (error) return <ErrorState what={t('map.map')} message={error} onRetry={() => void refresh()} />
  if (!found) return <LoadingRows rows={4} />
  const map = projectMap(resources, found.domains, found.connections)
  const domains = map.apps.flatMap((app) => app.domains.map(({ domain, slot }) => ({ domain, slot, app })))
  const databasesOf = (app: MapApp) => map.databases.filter((item) => app.databases.includes(item.resource.id))

  return (
    <div className="@container flex flex-col gap-6">
      {/* By its own width, in rem: with a larger text, three columns do not fit. */}
      <div data-testid="map" className="hidden grid-cols-[minmax(0,1fr)_4rem_minmax(0,1fr)_4rem_minmax(0,1fr)] @4xl:grid">
        <Column title={t('map.domains')} slots={map.slots} empty={domains.length ? null : <>{t('map.noDomains')} <Link className="underline underline-offset-4" to="/domains/new">{t('map.addDomain')}</Link></>}>
          {domains.map(({ domain, slot, app }) => (
            <Place key={`${domain.id}-${slot}`} slot={slot}><DomainBox domain={domain} app={app} projectId={projectId} /></Place>
          ))}
        </Column>
        <Lines slots={map.slots} lines={domains.map(({ domain, slot, app }) => ({ from: slot, to: app.slot, broken: broken(domain) }))} />
        <Column title={t('map.apps')} slots={map.slots} empty={map.apps.length ? null : t('map.none')}>
          {map.apps.map((app) => <Place key={app.resource.id} slot={app.slot}><AppBox app={app} databases={databasesOf(app)} projectId={projectId} /></Place>)}
        </Column>
        <Lines slots={map.slots} lines={map.apps.flatMap((app) => databasesOf(app).map((item) => ({ from: app.slot, to: item.slot, broken: false })))} />
        <Column title={t('map.databases')} slots={map.slots} empty={map.databases.length ? null : t('map.none')}>
          {map.databases.map((item) => <Place key={item.resource.id} slot={item.slot}><DatabaseBox item={item} projectId={projectId} /></Place>)}
        </Column>
      </div>

      <ul className="flex flex-col gap-4 @4xl:hidden">
        {map.apps.map((app) => (
          <li key={app.resource.id} className="nx-card">
            <div className="nx-well">
              {app.domains.map(({ domain }) => <div key={domain.id}><DomainBox domain={domain} app={app} projectId={projectId} /><Down broken={broken(domain)} /></div>)}
              <AppBox app={app} databases={databasesOf(app)} projectId={projectId} />
              {databasesOf(app).map((item) => <div key={item.resource.id}><Down /><DatabaseBox item={item} projectId={projectId} /></div>)}
            </div>
          </li>
        ))}
        {map.databases.filter((item) => !item.apps.length).map((item) => (
          <li key={item.resource.id} className="nx-card"><div className="nx-well"><DatabaseBox item={item} projectId={projectId} /></div></li>
        ))}
      </ul>

      <p className="text-sm text-fg-dim">{t('map.legend')}{domains.some(({ domain }) => broken(domain)) ? ` ${t('map.legendBroken')}` : ''}</p>
    </div>
  )
}

function Column({ title, slots, empty, children }: { title: string; slots: number; empty: ReactNode; children: ReactNode }) {
  return (
    <section aria-label={title} className="min-w-0">
      <h2 className="mb-4 text-sm font-medium text-fg-dim">{title}</h2>
      {empty ? <p className="text-sm text-fg-dim">{empty}</p> : <ul className="relative" style={{ height: `${slots * STEP}rem` }}>{children}</ul>}
    </section>
  )
}

const Place = ({ slot, children }: { slot: number; children: ReactNode }) => <li className="absolute inset-x-0" style={{ top: `${slot * STEP}rem` }}>{children}</li>

const stroke = (isBroken: boolean) => ({ stroke: isBroken ? 'var(--nx-err)' : 'var(--nx-ok)', strokeDasharray: isBroken ? '5 4' : undefined, strokeWidth: 2, fill: 'none', vectorEffect: 'non-scaling-stroke' as const })

/** The boxes say with words what each line joins. */
function Lines({ slots, lines }: { slots: number; lines: { from: number; to: number; broken: boolean }[] }) {
  const middle = (slot: number) => slot * STEP + BOX / 2
  return (
    <div aria-hidden className="pt-10">
      <svg className="block w-full" style={{ height: `${slots * STEP}rem` }} viewBox={`0 0 10 ${slots * STEP}`} preserveAspectRatio="none">
        {lines.map((line, index) => <path key={index} d={`M0 ${middle(line.from)} C5 ${middle(line.from)} 5 ${middle(line.to)} 10 ${middle(line.to)}`} {...stroke(line.broken)} />)}
      </svg>
    </div>
  )
}

/** On a phone. */
const Down = ({ broken: isBroken = false }: { broken?: boolean }) => (
  <svg aria-hidden className="ml-8 block h-6 w-1" viewBox="0 0 4 24" preserveAspectRatio="none"><path d="M2 0V24" {...stroke(isBroken)} /></svg>
)

function Box({ to, icon, name, children, says }: { to: string; icon: ReactNode; name: string; children: ReactNode; says: string }) {
  return (
    <Link to={to} className="flex h-18 min-w-0 items-center gap-3 rounded-xl border border-[var(--nx-card-border)] bg-well px-4 hover:bg-hover">
      <span className="nx-tile border border-[var(--nx-divider)]">{icon}</span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm font-medium text-fg" title={name}>{name}</span>
        <span className="flex min-w-0 items-center gap-2 overflow-hidden text-sm whitespace-nowrap text-fg-dim">{children}</span>
      </span>
      <span className="sr-only">{says}</span>
    </Link>
  )
}

function DomainBox({ domain, app, projectId }: { domain: MapDomain; app: MapApp; projectId: string }) {
  const { t } = useLocale()
  const state = domain.page ? domainState(domain.page) : undefined
  return (
    <Box to={domain.page ? `/domains/${domain.id}` : resourcePath(projectId, app.resource)} icon={<Globe aria-hidden />} name={domain.hostname} says={t('map.goesTo', { name: app.resource.name })}>
      {state ? <StatusBadge tone={state.tone} label={t(state.label)} /> : t('map.goesTo', { name: app.resource.name })}
    </Box>
  )
}

function AppBox({ app, databases, projectId }: { app: MapApp; databases: MapDatabase[]; projectId: string }) {
  const { t } = useLocale()
  const { resource, domains } = app
  const without = domains.length ? '' : t(resource.kind === 'job' ? 'map.job' : resource.kind === 'compose' || resource.address ? 'map.noDomain' : 'map.noVisits')
  const says = [
    domains.length ? t('map.opens', { names: names(domains.map((item) => item.domain)) }) : '',
    databases.length ? t('map.uses', { names: names(databases.map((item) => item.resource)) }) : '',
  ].filter(Boolean).join('. ')
  return (
    <Box to={resourcePath(projectId, resource)} icon={<ResourceIcon resource={resource} />} name={resource.name} says={says}>
      <ResourceState resource={resource} />{without ? <span className="truncate">{without}</span> : null}
    </Box>
  )
}

function DatabaseBox({ item, projectId }: { item: MapDatabase; projectId: string }) {
  const { t } = useLocale()
  return (
    <Box to={resourcePath(projectId, item.resource)} icon={<ResourceIcon resource={item.resource} />} name={item.resource.name} says={item.apps.length ? t('map.usedBy', { names: item.apps.join(', ') }) : ''}>
      <ResourceState resource={item.resource} />{item.apps.length ? null : <span className="truncate">{t('map.unused')}</span>}
    </Box>
  )
}
