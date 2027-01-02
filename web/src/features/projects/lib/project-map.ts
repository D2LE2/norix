import type { DomainPage } from '../../domains/services/domain-page-api'
import type { ProjectResource } from '../services/project-page-api'

export type Connection = { app_id: string; database_id: string }
/** A Compose file keeps the name of its domain, and not its state. */
export type MapDomain = Pick<DomainPage, 'id' | 'hostname'> & { page?: DomainPage }
export type MapApp = { resource: ProjectResource; slot: number; domains: { domain: MapDomain; slot: number }[]; databases: string[] }
export type MapDatabase = { resource: ProjectResource; slot: number; apps: string[] }
export type ProjectMap = { apps: MapApp[]; databases: MapDatabase[]; slots: number }

/**
 * Gives each box a place from top to bottom. The apps with a domain and a database go first, and what is joined
 * goes at the same height when it fits, so that the lines cross as little as possible.
 */
export function projectMap(resources: ProjectResource[], domains: DomainPage[], connections: Connection[]): ProjectMap {
  const databases = resources.filter((item) => item.kind === 'database')
  const found = resources
    .filter((item) => item.kind !== 'database')
    .map((resource) => ({
      resource,
      domains: resource.kind === 'app'
        ? domains.filter((domain) => domain.app_id === resource.id).map((page): MapDomain => ({ id: page.id, hostname: page.hostname, page }))
        : resource.domain ? [{ id: resource.id, hostname: resource.domain }] : [],
      databases: connections.filter((item) => item.app_id === resource.id && databases.some((database) => database.id === item.database_id)).map((item) => item.database_id),
    }))
  const order = (app: (typeof found)[number]) => (app.domains.length ? 0 : 2) + (app.databases.length ? 0 : 1) + (app.resource.kind === 'job' ? 4 : 0)
  found.sort((a, b) => order(a) - order(b)) // and then as they come: by name

  let slot = 0
  const apps = found.map((app): MapApp => {
    const first = slot
    slot += Math.max(1, app.domains.length)
    return { ...app, slot: first, domains: app.domains.map((domain, index) => ({ domain, slot: first + index })) }
  })
  let free = 0
  const users = (id: string) => apps.filter((app) => app.databases.includes(id))
  const first = (id: string) => users(id)[0]?.slot ?? Infinity
  const placed = [...databases].sort((a, b) => (first(a.id) === first(b.id) ? 0 : first(a.id) - first(b.id))).map((resource): MapDatabase => {
    const wanted = first(resource.id)
    const at = Number.isFinite(wanted) ? Math.max(free, wanted) : free
    free = at + 1
    return { resource, slot: at, apps: users(resource.id).map((app) => app.resource.name) }
  })
  return { apps, databases: placed, slots: Math.max(slot, free, 1) }
}
