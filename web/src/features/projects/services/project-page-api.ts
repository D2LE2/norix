import { opsFetch } from '../../ops/services/ops-api'

export type ProjectResource = {
  kind: 'app' | 'database' | 'compose'
  id: string
  name: string
  /** Empty for databases and Compose files: every environment of the project has them. */
  environment_id: string
  source: string
  from_git: boolean
  status: string
  domain: string
  address: string
  nodes: string
  /** The last deployment. A Compose file does not keep it. */
  changed_at: string | null
}

/** A project in one answer (internal/db/project_page.go). */
export type ProjectPage = {
  id: string
  name: string
  environments: { id: string; name: string; slug: string }[]
  resources: ProjectResource[]
}

export const getProjectPage = (id: string) => opsFetch<ProjectPage>(`/projects/${encodeURIComponent(id)}`)

export function resourcePath(projectId: string, resource: Pick<ProjectResource, 'kind' | 'id'>) {
  if (resource.kind === 'database') return `/databases/${resource.id}`
  return `/projects/${projectId}/${resource.kind === 'compose' ? 'compose' : 'workloads'}/${resource.id}`
}
