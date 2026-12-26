import { create } from '@bufbuild/protobuf'
import { UpdateWorkloadRequestSchema, WorkloadSchema, type Workload } from '../../../gen/v1/workload_pb'
import { opsFetch } from '../../ops/services/ops-api'
import { deployFromGit, deployWorkload, saveWorkload } from './projects-api'

/** One deployment, with the version that it made (internal/db/app_deployments.go). */
export type AppDeployment = {
  id: string
  version: number
  status: string
  live: boolean
  source: string
  image: string
  /** Empty when Norix no longer keeps that version. */
  release_id: string
  at: string
}

export async function listAppDeployments(id: string) {
  return (await opsFetch<{ deployments: AppDeployment[] | null }>(`/apps/${encodeURIComponent(id)}/deployments`)).deployments ?? []
}

export const fromGit = (app: Workload) => app.sourceKind === 'git' || !!app.gitUrl

/** Its image does not exist yet: Norix has to build it first. */
export const needsBuild = (app: Workload) => fromGit(app) && (!app.imageOrSource || app.imageOrSource === 'pending-build')

export type AppPatch = Partial<
  Pick<
    Workload,
    | 'name' | 'imageOrSource' | 'containerPort' | 'preferredHostPort' | 'replicaCount' | 'scheduleStrategy' | 'preferredZone' | 'preferredNodeId'
    | 'gitUrl' | 'gitRef' | 'dockerfilePath' | 'memoryLimitMb' | 'envVars' | 'updateStrategy' | 'maxSurge' | 'maxUnavailable' | 'probeSpecJson' | 'volumeMounts'
  >
>

/** Changes some values and keeps the others: the server replaces the whole application. */
export function patchApp(app: Workload, patch: AppPatch) {
  return saveWorkload(create(UpdateWorkloadRequestSchema, { workload: create(WorkloadSchema, { ...app, preferredNodeId: app.preferredNodeId ?? '', ...patch }) }))
}

export function buildApp(app: Workload) {
  return deployFromGit({ workloadId: app.id, gitUrl: app.gitUrl, gitRef: app.gitRef || 'main', dockerfilePath: app.dockerfilePath || 'Dockerfile', containerPort: app.containerPort || 80 })
}

export async function deployApp(app: Workload) {
  if (needsBuild(app)) await buildApp(app)
  else await deployWorkload(app.id, app.containerPort || 80, app.preferredHostPort || 0)
}
