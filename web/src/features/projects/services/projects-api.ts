import { create } from '@bufbuild/protobuf'
import { projectClient, workloadClient } from '../../../api/clients'
import {
  AnalyzeComposeFromGitRequestSchema,
  ComposeServiceSpecSchema,
  ComposeStackActionRequestSchema,
  CreateComposeStackRequestSchema,
  GetComposeStackRequestSchema,
  ListComposeStacksRequestSchema,
  UpdateComposeStackRequestSchema,
  type ComposeStack,
  type ComposeStackLogLine,
  CreateProjectRequestSchema,
  CreateWorkloadRequestSchema,
  DeleteNotificationChannelRequestSchema,
  CreateEnvironmentRequestSchema,
  DeleteEnvironmentRequestSchema,
  DeleteProjectRequestSchema,
  DeleteWorkloadRequestSchema,
  ListEnvironmentsRequestSchema,
  ListProjectSharedVariablesRequestSchema,
  UpsertProjectSharedVariableRequestSchema,
  DeleteProjectSharedVariableRequestSchema,
  ListEnvironmentSharedVariablesRequestSchema,
  UpsertEnvironmentSharedVariableRequestSchema,
  DeleteEnvironmentSharedVariableRequestSchema,
  ListApplicationSharedVariablesRequestSchema,
  UpsertApplicationSharedVariableRequestSchema,
  DeleteApplicationSharedVariableRequestSchema,
  ListWorkloadVariableRefsRequestSchema,
  UpsertWorkloadVariableRefRequestSchema,
  DeleteWorkloadVariableRefRequestSchema,
  ListSharedVariableCatalogRequestSchema,
  UpdateEnvironmentRequestSchema,
  ListNotificationChannelsRequestSchema,
  UpsertNotificationChannelRequestSchema,
  type NotificationChannel,
  DeployComposeStackRequestSchema,
  DeployFromGitRequestSchema,
  DeployRequestSchema,
  GetBuildLogsRequestSchema,
  GetWorkloadLogsRequestSchema,
  ListBuildsRequestSchema,
  ListAppTemplatesRequestSchema,
  DeployAppTemplateRequestSchema,
  type AppTemplate,
  ListProjectsRequestSchema,
  ListWorkloadReleasesRequestSchema,
  ListWorkloadsRequestSchema,
  RevealWorkloadEnvRequestSchema,
  RollbackWorkloadRequestSchema,
  StopWorkloadRequestSchema,
  RuntimeType,
  UpdateWorkloadRequestSchema,
  WorkloadSchema,
  VolumeMountSchema,
  BackupWorkloadVolumeRequestSchema,
  DeleteWorkloadVolumeRequestSchema,
  type Build,
  type ComposeServiceSpec,
  type Environment,
  type Project,
  type Workload,
  type WorkloadRelease,
  type VolumeMount,
} from '../../../gen/v1/workload_pb'

export async function listProjects(): Promise<Project[]> {
  const response = await projectClient.listProjects(create(ListProjectsRequestSchema, {}))
  return response.projects
}

export async function listAppTemplates(): Promise<AppTemplate[]> {
  const response = await projectClient.listAppTemplates(create(ListAppTemplatesRequestSchema, {}))
  return response.templates
}

export async function deployAppTemplate(input: {
  templateId: string
  projectId: string
  environmentId: string
  workloadName?: string
  envOverrides?: Record<string, string>
}): Promise<{ workload: Workload; hostPort: number; deployStatus: string }> {
  const response = await projectClient.deployAppTemplate(
    create(DeployAppTemplateRequestSchema, {
      templateId: input.templateId,
      projectId: input.projectId,
      environmentId: input.environmentId,
      workloadName: input.workloadName ?? '',
      envOverrides: input.envOverrides ?? {},
    }),
  )
  if (!response.workload) throw new Error('Workload was not returned')
  return {
    workload: response.workload,
    hostPort: response.hostPort,
    deployStatus: response.deployStatus,
  }
}

export async function createProject(name: string): Promise<Project> {
  const response = await projectClient.createProject(create(CreateProjectRequestSchema, { name }))
  if (!response.project) throw new Error('Project was not returned')
  return response.project
}

export async function deleteProject(id: string): Promise<void> {
  await projectClient.deleteProject(create(DeleteProjectRequestSchema, { id }))
}

export async function listNotificationChannels(projectId: string): Promise<NotificationChannel[]> {
  const response = await projectClient.listNotificationChannels(
    create(ListNotificationChannelsRequestSchema, { projectId }),
  )
  return response.channels
}

export async function upsertNotificationChannel(input: {
  id?: string
  projectId: string
  name: string
  kind: string
  target?: string
  events: string[]
  enabled: boolean
}): Promise<NotificationChannel> {
  const response = await projectClient.upsertNotificationChannel(
    create(UpsertNotificationChannelRequestSchema, {
      id: input.id ?? '',
      projectId: input.projectId,
      name: input.name,
      kind: input.kind,
      target: input.target ?? '',
      events: input.events,
      enabled: input.enabled,
    }),
  )
  if (!response.channel) throw new Error('Notification channel was not returned')
  return response.channel
}

export async function deleteNotificationChannel(id: string): Promise<void> {
  await projectClient.deleteNotificationChannel(create(DeleteNotificationChannelRequestSchema, { id }))
}

export async function listWorkloads(projectId: string, environmentId = ''): Promise<Workload[]> {
  const response = await workloadClient.listWorkloads(create(ListWorkloadsRequestSchema, { projectId, environmentId }))
  return response.workloads
}

export async function listEnvironments(projectId: string): Promise<Environment[]> {
  const response = await projectClient.listEnvironments(create(ListEnvironmentsRequestSchema, { projectId }))
  return response.environments
}

export async function createEnvironment(input: {
  projectId: string
  name: string
  slug?: string
}): Promise<Environment> {
  const response = await projectClient.createEnvironment(
    create(CreateEnvironmentRequestSchema, {
      projectId: input.projectId,
      name: input.name,
      slug: input.slug ?? '',
    }),
  )
  if (!response.environment) throw new Error('Environment was not returned')
  return response.environment
}

export async function updateEnvironment(input: {
  id: string
  name: string
  slug: string
}): Promise<Environment> {
  const response = await projectClient.updateEnvironment(
    create(UpdateEnvironmentRequestSchema, { id: input.id, name: input.name, slug: input.slug }),
  )
  if (!response.environment) throw new Error('Environment was not returned')
  return response.environment
}

export async function deleteEnvironment(id: string): Promise<void> {
  await projectClient.deleteEnvironment(create(DeleteEnvironmentRequestSchema, { id }))
}

export type ScopedVariableItem = { key: string; value: string; isSecret: boolean }

function mapScopedVariableEntries(
  entries: { key: string; value: string; isSecret: boolean }[],
): ScopedVariableItem[] {
  return entries.map((e) => ({ key: e.key, value: e.value, isSecret: e.isSecret }))
}

export async function listProjectSharedVariables(projectId: string): Promise<ScopedVariableItem[]> {
  const response = await projectClient.listProjectSharedVariables(
    create(ListProjectSharedVariablesRequestSchema, { projectId }),
  )
  return mapScopedVariableEntries(response.entries)
}

export async function upsertProjectSharedVariable(
  projectId: string,
  key: string,
  value: string,
  isSecret: boolean,
): Promise<void> {
  await projectClient.upsertProjectSharedVariable(
    create(UpsertProjectSharedVariableRequestSchema, { projectId, key, value, isSecret }),
  )
}

export async function deleteProjectSharedVariable(projectId: string, key: string): Promise<void> {
  await projectClient.deleteProjectSharedVariable(
    create(DeleteProjectSharedVariableRequestSchema, { projectId, key }),
  )
}

export async function listEnvironmentSharedVariables(
  projectId: string,
  environmentId: string,
): Promise<ScopedVariableItem[]> {
  const response = await projectClient.listEnvironmentSharedVariables(
    create(ListEnvironmentSharedVariablesRequestSchema, { projectId, environmentId }),
  )
  return mapScopedVariableEntries(response.entries)
}

export async function upsertEnvironmentSharedVariable(
  projectId: string,
  environmentId: string,
  key: string,
  value: string,
  isSecret: boolean,
): Promise<void> {
  await projectClient.upsertEnvironmentSharedVariable(
    create(UpsertEnvironmentSharedVariableRequestSchema, {
      projectId,
      environmentId,
      key,
      value,
      isSecret,
    }),
  )
}

export async function deleteEnvironmentSharedVariable(
  projectId: string,
  environmentId: string,
  key: string,
): Promise<void> {
  await projectClient.deleteEnvironmentSharedVariable(
    create(DeleteEnvironmentSharedVariableRequestSchema, { projectId, environmentId, key }),
  )
}

export type WorkloadVariableRefItem = {
  id: string
  storeId: string
  scopeType: string
  scopeId: string
  entryKey: string
  alias: string
  isSecret: boolean
}

export type SharedVariableCatalogItem = {
  storeId: string
  scopeType: string
  scopeId: string
  scopeName: string
  key: string
  isSecret: boolean
}

export async function listApplicationSharedVariables(workloadId: string): Promise<ScopedVariableItem[]> {
  const response = await workloadClient.listApplicationSharedVariables(
    create(ListApplicationSharedVariablesRequestSchema, { workloadId }),
  )
  return mapScopedVariableEntries(response.entries)
}

export async function upsertApplicationSharedVariable(
  workloadId: string,
  key: string,
  value: string,
  isSecret: boolean,
): Promise<void> {
  await workloadClient.upsertApplicationSharedVariable(
    create(UpsertApplicationSharedVariableRequestSchema, { workloadId, key, value, isSecret }),
  )
}

export async function deleteApplicationSharedVariable(workloadId: string, key: string): Promise<void> {
  await workloadClient.deleteApplicationSharedVariable(
    create(DeleteApplicationSharedVariableRequestSchema, { workloadId, key }),
  )
}

export async function listWorkloadVariableRefs(workloadId: string): Promise<WorkloadVariableRefItem[]> {
  const response = await workloadClient.listWorkloadVariableRefs(
    create(ListWorkloadVariableRefsRequestSchema, { workloadId }),
  )
  return response.refs.map((ref) => ({
    id: ref.id,
    storeId: ref.storeId,
    scopeType: ref.scopeType,
    scopeId: ref.scopeId,
    entryKey: ref.entryKey,
    alias: ref.alias,
    isSecret: ref.isSecret,
  }))
}

export async function upsertWorkloadVariableRef(
  workloadId: string,
  storeId: string,
  entryKey: string,
  alias = '',
): Promise<void> {
  await workloadClient.upsertWorkloadVariableRef(
    create(UpsertWorkloadVariableRefRequestSchema, { workloadId, storeId, entryKey, alias }),
  )
}

export async function deleteWorkloadVariableRef(
  workloadId: string,
  storeId: string,
  entryKey: string,
): Promise<void> {
  await workloadClient.deleteWorkloadVariableRef(
    create(DeleteWorkloadVariableRefRequestSchema, { workloadId, storeId, entryKey }),
  )
}

export async function listSharedVariableCatalog(workloadId: string): Promise<SharedVariableCatalogItem[]> {
  const response = await workloadClient.listSharedVariableCatalog(
    create(ListSharedVariableCatalogRequestSchema, { workloadId }),
  )
  return response.items.map((item) => ({
    storeId: item.storeId,
    scopeType: item.scopeType,
    scopeId: item.scopeId,
    scopeName: item.scopeName,
    key: item.key,
    isSecret: item.isSecret,
  }))
}

export async function createWorkload(input: {
  projectId: string
  environmentId?: string
  name: string
  imageOrSource?: string
  containerPort?: number
  preferredHostPort?: number
  sourceKind?: 'image' | 'git'
  gitUrl?: string
  gitRef?: string
  dockerfilePath?: string
  replicaCount?: number
  scheduleStrategy?: string
  requireKvm?: boolean
  preferredZone?: string
  memoryLimitMb?: number
  preferredNodeId?: string
  envVars?: Record<string, string>
  volumeMounts?: VolumeMount[]
}): Promise<Workload> {
  const sourceKind = input.sourceKind ?? (input.gitUrl ? 'git' : 'image')
  const response = await workloadClient.createWorkload(create(CreateWorkloadRequestSchema, {
    workload: create(WorkloadSchema, {
      projectId: input.projectId,
      environmentId: input.environmentId ?? '',
      name: input.name,
      imageOrSource: input.imageOrSource || (sourceKind === 'git' ? 'pending-build' : ''),
      runtime: RuntimeType.CONTAINER,
      cpuShares: 1024,
      memoryLimitMb: BigInt(input.memoryLimitMb ?? 512),
      containerPort: input.containerPort ?? 80,
      preferredHostPort: input.preferredHostPort ?? 0,
      sourceKind,
      gitUrl: input.gitUrl ?? '',
      gitRef: input.gitRef ?? 'main',
      dockerfilePath: input.dockerfilePath ?? 'Dockerfile',
      replicaCount: input.replicaCount ?? 1,
      scheduleStrategy: input.scheduleStrategy ?? 'spread',
      requireKvm: input.requireKvm ?? false,
      preferredZone: input.preferredZone ?? 'default',
      preferredNodeId: input.preferredNodeId,
      envVars: input.envVars ?? {},
      volumeMounts: input.volumeMounts ?? [],
    }),
  }))
  if (!response.workload) throw new Error('Workload was not returned')
  return response.workload
}

export async function deleteWorkload(id: string): Promise<void> {
  await workloadClient.deleteWorkload(create(DeleteWorkloadRequestSchema, { id }))
}

/** Only accepted for an "orphaned" workload: its node is offline and never confirmed. */
export async function forceDeleteWorkload(id: string): Promise<void> {
  await workloadClient.deleteWorkload(create(DeleteWorkloadRequestSchema, { id, force: true }))
}

export async function updateWorkload(input: {
  id: string
  projectId: string
  name: string
  imageOrSource?: string
  containerPort?: number
  preferredHostPort?: number
  replicaCount?: number
  scheduleStrategy?: string
  requireKvm?: boolean
  preferredZone?: string
  sourceKind?: string
  gitUrl?: string
  gitRef?: string
  dockerfilePath?: string
  memoryLimitMb?: number
  preferredNodeId?: string
  cpuShares?: number
  envVars?: Record<string, string>
  updateStrategy?: string
  maxSurge?: number
  maxUnavailable?: number
  probeSpecJson?: string
  volumeMounts?: VolumeMount[]
}): Promise<Workload> {
  const response = await workloadClient.updateWorkload(create(UpdateWorkloadRequestSchema, {
    workload: create(WorkloadSchema, {
      id: input.id,
      projectId: input.projectId,
      name: input.name,
      imageOrSource: input.imageOrSource || '',
      runtime: RuntimeType.CONTAINER,
      cpuShares: input.cpuShares ?? 1024,
      memoryLimitMb: BigInt(input.memoryLimitMb ?? 512),
      containerPort: input.containerPort ?? 80,
      preferredHostPort: input.preferredHostPort ?? 0,
      sourceKind: input.sourceKind || (input.gitUrl ? 'git' : 'image'),
      gitUrl: input.gitUrl ?? '',
      gitRef: input.gitRef ?? 'main',
      dockerfilePath: input.dockerfilePath ?? 'Dockerfile',
      replicaCount: input.replicaCount ?? 1,
      scheduleStrategy: input.scheduleStrategy ?? 'spread',
      requireKvm: input.requireKvm ?? false,
      preferredZone: input.preferredZone ?? 'default',
      preferredNodeId: input.preferredNodeId,
      envVars: input.envVars ?? {},
      updateStrategy: input.updateStrategy ?? 'rolling',
      maxSurge: input.maxSurge ?? 1,
      maxUnavailable: input.maxUnavailable ?? 0,
      probeSpecJson: input.probeSpecJson ?? '',
      volumeMounts: input.volumeMounts ?? [],
    }),
  }))
  if (!response.workload) throw new Error('Workload was not returned')
  return response.workload
}

export function parseVolumeMountsJson(raw: string): VolumeMount[] {
  const trimmed = raw.trim()
  if (!trimmed) return []
  const parsed = JSON.parse(trimmed) as Array<{ name?: string; mount_path?: string; mountPath?: string; read_only?: boolean; readOnly?: boolean }>
  if (!Array.isArray(parsed)) throw new Error('volume mounts must be a JSON array')
  return parsed.map((m) => create(VolumeMountSchema, {
    name: (m.name ?? '').trim(),
    mountPath: (m.mount_path ?? m.mountPath ?? '').trim(),
    readOnly: Boolean(m.read_only ?? m.readOnly),
  }))
}

export async function backupWorkloadVolume(workloadId: string, volumeName: string): Promise<{ opId: string; status: string }> {
  const response = await workloadClient.backupWorkloadVolume(create(BackupWorkloadVolumeRequestSchema, {
    workloadId,
    volumeName,
  }))
  return { opId: response.opId, status: response.status }
}

export async function deleteWorkloadVolume(workloadId: string, volumeName: string): Promise<{ opId: string; status: string }> {
  const response = await workloadClient.deleteWorkloadVolume(create(DeleteWorkloadVolumeRequestSchema, {
    workloadId,
    volumeName,
    confirm: true,
  }))
  return { opId: response.opId, status: response.status }
}

export async function stopWorkload(id: string): Promise<void> {
  await workloadClient.stopWorkload(create(StopWorkloadRequestSchema, { workloadId: id }))
}

export async function deployWorkload(id: string, containerPort?: number, hostPort?: number) {
  const response = await workloadClient.deploy(create(DeployRequestSchema, {
    workload: create(WorkloadSchema, { id }),
    containerPort: containerPort ?? 0,
    hostPort: hostPort ?? 0,
  }))
  return response
}

export async function getWorkloadLogs(workloadId: string, tailLines = 100): Promise<string[]> {
  const response = await workloadClient.getWorkloadLogs(create(GetWorkloadLogsRequestSchema, {
    workloadId,
    tailLines,
  }))
  return response.lines
}

export async function deployFromGit(input: {
  workloadId: string
  gitUrl: string
  gitRef?: string
  dockerfilePath?: string
  containerPort?: number
}) {
  return workloadClient.deployFromGit(create(DeployFromGitRequestSchema, {
    workloadId: input.workloadId,
    gitUrl: input.gitUrl,
    gitRef: input.gitRef ?? 'main',
    dockerfilePath: input.dockerfilePath ?? 'Dockerfile',
    containerPort: input.containerPort ?? 80,
  }))
}

export type ComposeStackAction = 'start' | 'stop' | 'redeploy' | 'delete'

export interface ComposeStackSettings {
  /** Services that keep a published host port. Everything else stays internal (#146). */
  publicServices?: string[]
  /** service → hostname. Routed through Caddy with HTTPS/WSS (#146). */
  domains?: Record<string, string>
  /** NAME → value. Write-only: values are never returned by the API (#145). */
  variables?: Record<string, string>
}

export async function createComposeStack(input: {
  projectId: string
  name: string
  gitUrl: string
  gitRef?: string
  composePath?: string
} & ComposeStackSettings): Promise<ComposeStack | undefined> {
  const response = await workloadClient.createComposeStack(create(CreateComposeStackRequestSchema, {
    projectId: input.projectId,
    name: input.name,
    gitUrl: input.gitUrl,
    gitRef: input.gitRef ?? 'main',
    composePath: input.composePath ?? 'docker-compose.yml',
    publicServices: input.publicServices ?? [],
    domains: input.domains ?? {},
    variables: input.variables ?? {},
  }))
  return response.stack
}

/**
 * Replaces public services and domains. Variables are upserted: a non-empty
 * value sets it, an empty value deletes it (#145).
 */
export async function updateComposeStack(input: { id: string } & ComposeStackSettings): Promise<ComposeStack | undefined> {
  const response = await workloadClient.updateComposeStack(create(UpdateComposeStackRequestSchema, {
    id: input.id,
    publicServices: input.publicServices ?? [],
    domains: input.domains ?? {},
    variables: input.variables ?? {},
  }))
  return response.stack
}

export async function listComposeStacks(projectId: string): Promise<ComposeStack[]> {
  const response = await workloadClient.listComposeStacks(create(ListComposeStacksRequestSchema, { projectId }))
  return response.stacks
}

export async function getComposeStack(id: string, service = '', tailLines = 300): Promise<{
  stack?: ComposeStack
  logs: ComposeStackLogLine[]
}> {
  const response = await workloadClient.getComposeStack(create(GetComposeStackRequestSchema, { id, service, tailLines }))
  return { stack: response.stack, logs: response.logs }
}

export async function composeStackAction(id: string, action: ComposeStackAction, purgeVolumes = false): Promise<ComposeStack | undefined> {
  const response = await workloadClient.composeStackAction(create(ComposeStackActionRequestSchema, {
    id,
    action,
    // Only honoured for delete: removes named volumes and the checkout (#147).
    purgeVolumes: action === 'delete' && purgeVolumes,
  }))
  return response.stack
}

export async function analyzeComposeFromGit(input: {
  gitUrl: string
  gitRef?: string
  composePath?: string
}) {
  return workloadClient.analyzeComposeFromGit(create(AnalyzeComposeFromGitRequestSchema, {
    gitUrl: input.gitUrl,
    gitRef: input.gitRef ?? 'main',
    composePath: input.composePath ?? 'docker-compose.yml',
  }))
}

export async function deployComposeStack(input: {
  projectId: string
  stackName: string
  gitUrl: string
  gitRef?: string
  composePath?: string
  services: ComposeServiceSpec[]
}) {
  return workloadClient.deployComposeStack(create(DeployComposeStackRequestSchema, {
    projectId: input.projectId,
    stackName: input.stackName,
    gitUrl: input.gitUrl,
    gitRef: input.gitRef ?? 'main',
    composePath: input.composePath ?? 'docker-compose.yml',
    services: input.services.map((svc) => create(ComposeServiceSpecSchema, {
      name: svc.name,
      image: svc.image,
      buildContext: svc.buildContext,
      dockerfile: svc.dockerfile,
      containerPorts: svc.containerPorts,
      publishedPorts: svc.publishedPorts,
      dependsOn: svc.dependsOn,
      environment: svc.environment,
      enabled: svc.enabled,
      exposePublic: svc.exposePublic,
      hostPort: svc.hostPort,
      containerPort: svc.containerPort,
      hasBuild: svc.hasBuild,
      hasImage: svc.hasImage,
    })),
  }))
}

export async function listBuilds(workloadId: string): Promise<Build[]> {
  const response = await workloadClient.listBuilds(create(ListBuildsRequestSchema, { workloadId }))
  return response.builds
}

export async function getBuildLogs(buildId: string, tailLines = 200): Promise<{ build?: Build; lines: string[] }> {
  const response = await workloadClient.getBuildLogs(create(GetBuildLogsRequestSchema, {
    buildId,
    tailLines,
  }))
  return { build: response.build, lines: response.lines }
}

export async function listWorkloadReleases(workloadId: string, limit = 20): Promise<WorkloadRelease[]> {
  const response = await workloadClient.listWorkloadReleases(create(ListWorkloadReleasesRequestSchema, {
    workloadId,
    limit,
  }))
  return response.releases
}

export async function rollbackWorkload(workloadId: string, releaseId: string) {
  return workloadClient.rollbackWorkload(create(RollbackWorkloadRequestSchema, {
    workloadId,
    releaseId,
  }))
}

export async function revealWorkloadEnv(workloadId: string): Promise<Record<string, string>> {
  const response = await workloadClient.revealWorkloadEnv(create(RevealWorkloadEnvRequestSchema, {
    workloadId,
  }))
  return response.envVars
}
