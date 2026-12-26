import { opsFetch } from '../ops/services/ops-api'

/** The first page in one answer (internal/db/home.go). */
export type Home = {
  projects: { id: string; name: string; environments: number; resources: number; failing: number; busy: number; running: number }[]
  attention: { kind: string; id: string; project_id: string; name: string; detail: string; answers: boolean; since: string }[]
  deployments: { id: string; workload_id: string; project_id: string; name: string; place: string; status: string; at: string }[]
}

export const getHome = () => opsFetch<Home>('/home')
