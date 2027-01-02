import { create, type MessageInitShape } from '@bufbuild/protobuf'
import { createClient } from '@connectrpc/connect'
import { transport } from '../../../api/clients'
import {
  AnswerSandboxApprovalRequestSchema,
  ChangeSandboxModelRequestSchema,
  ConnectSandboxModelRequestSchema,
  DisconnectSandboxModelRequestSchema,
  ListSandboxModelUsageRequestSchema,
  ListSandboxModelsRequestSchema,
  SetSandboxModelBudgetRequestSchema,
  SetSandboxModelPricesRequestSchema,
  type SandboxModelBudgetSchema,
  type SandboxModelPriceSchema,
  GetSandboxLimitsRequestSchema,
  ListSandboxApprovalsRequestSchema,
  ListSandboxUsageRequestSchema,
  SetSandboxLimitsRequestSchema,
  SetSandboxPolicyRequestSchema,
  type SandboxLimitsSchema,
  type SandboxPolicySchema,
  BuildSandboxTemplateRequestSchema,
  CreateSandboxVolumeRequestSchema,
  DeleteSandboxSnapshotRequestSchema,
  DeleteSandboxTemplateRequestSchema,
  DeleteSandboxVolumeRequestSchema,
  GetSandboxTemplateRequestSchema,
  ListSandboxPoliciesRequestSchema,
  ListSandboxPoolsRequestSchema,
  ListSandboxSnapshotsRequestSchema,
  ListSandboxTemplatesRequestSchema,
  ListSandboxVolumesRequestSchema,
  SetSandboxPoolRequestSchema,
  CheckSandboxPortRequestSchema,
  CloseSandboxPortRequestSchema,
  CreateSandboxRequestSchema,
  DeleteSandboxFileRequestSchema,
  DestroySandboxRequestSchema,
  ExposeSandboxPortRequestSchema,
  ExtendSandboxRequestSchema,
  ForkSandboxRequestSchema,
  GetSandboxMetricsRequestSchema,
  GetSandboxPlaceRequestSchema,
  GetSandboxRequestSchema,
  ListSandboxAgentsRequestSchema,
  ListSandboxDestinationsRequestSchema,
  ListSandboxesRequestSchema,
  ListSandboxEventsRequestSchema,
  ListSandboxFilesRequestSchema,
  PauseSandboxRequestSchema,
  SandboxService,
  SandboxState,
  SetSandboxEgressRequestSchema,
  SnapshotSandboxRequestSchema,
  StartSandboxRequestSchema,
  StopSandboxRequestSchema,
  type Sandbox,
} from '../../../gen/v1/sandbox_pb'
import { sessionStore } from '../../auth/services/session'

/** Here, and not with the others: only these pages download it. */
const sandboxClient = createClient(SandboxService, transport)

const ended = (item: Sandbox) => [SandboxState.EXPIRED, SandboxState.DELETED].includes(item.state) || ['destroyed', 'expired'].includes(item.status)

/** Sandboxes that can still be used, and if there is a place to start new ones. */
export async function listSandboxes(): Promise<{ sandboxes: Sandbox[]; available: boolean }> {
  const { sandboxes, available } = await sandboxClient.listSandboxes(create(ListSandboxesRequestSchema, {}))
  // `warm-`: prepared in advance by the panel, nobody asked for them yet.
  return { available, sandboxes: sandboxes.filter((item) => !ended(item) && !item.name.startsWith('warm-')) }
}

/** `sandbox` is null when it ended. */
export async function getSandbox(id: string) {
  const { sandbox, portsAvailable } = await sandboxClient.getSandbox(create(GetSandboxRequestSchema, { id }))
  return { sandbox: sandbox && !ended(sandbox) ? sandbox : null, portsAvailable }
}

export async function createSandbox(input: MessageInitShape<typeof CreateSandboxRequestSchema>): Promise<Sandbox> {
  const response = await sandboxClient.createSandbox(create(CreateSandboxRequestSchema, input))
  if (!response.sandbox) throw new Error('empty answer')
  return response.sandbox
}

/** Where it would start now. The error says why nobody can take it. */
export const getPlace = (input: MessageInitShape<typeof GetSandboxPlaceRequestSchema>) => sandboxClient.getSandboxPlace(create(GetSandboxPlaceRequestSchema, input))
export const listAgents = async () => (await sandboxClient.listSandboxAgents(create(ListSandboxAgentsRequestSchema))).agents
export const startSandbox = (id: string) => sandboxClient.startSandbox(create(StartSandboxRequestSchema, { id }))
export const stopSandbox = (id: string) => sandboxClient.stopSandbox(create(StopSandboxRequestSchema, { id }))
export const pauseSandbox = (id: string) => sandboxClient.pauseSandbox(create(PauseSandboxRequestSchema, { id }))
/** They answer when the copies are made: it can take minutes. */
export const copySandbox = (input: MessageInitShape<typeof SnapshotSandboxRequestSchema>) => sandboxClient.snapshotSandbox(create(SnapshotSandboxRequestSchema, input))
export const forkSandbox = (input: MessageInitShape<typeof ForkSandboxRequestSchema>) => sandboxClient.forkSandbox(create(ForkSandboxRequestSchema, input))
export const getMetrics = async (id: string) => (await sandboxClient.getSandboxMetrics(create(GetSandboxMetricsRequestSchema, { id }))).metrics
export const listEvents = (id: string) => sandboxClient.listSandboxEvents(create(ListSandboxEventsRequestSchema, { id, limit: 500 }))
export const listDestinations = async (id: string) => (await sandboxClient.listSandboxDestinations(create(ListSandboxDestinationsRequestSchema, { id }))).destinations
export const extendSandbox = (id: string, ttlSeconds: number) => sandboxClient.extendSandbox(create(ExtendSandboxRequestSchema, { id, ttlSeconds }))
export const destroySandbox = (id: string) => sandboxClient.destroySandbox(create(DestroySandboxRequestSchema, { id }))
/** It answers when the node has the new rules. */
export const setEgress = (id: string, egressMode: string, egressAllow: string[]) => sandboxClient.setSandboxEgress(create(SetSandboxEgressRequestSchema, { id, egressMode, egressAllow }))
export const openPort = async (id: string, port: number, access: string, domain: string) => (await sandboxClient.exposeSandboxPort(create(ExposeSandboxPortRequestSchema, { id, port, access, domain }))).port
/** Looks at the DNS for the code of its name (#829). */
export const checkPort = (id: string, port: number) => sandboxClient.checkSandboxPort(create(CheckSandboxPortRequestSchema, { id, port }))
export const closePort = (id: string, port: number) => sandboxClient.closeSandboxPort(create(CloseSandboxPortRequestSchema, { id, port }))
export const listFiles = (id: string, path: string) => sandboxClient.listSandboxFiles(create(ListSandboxFilesRequestSchema, { id, path }))
export const deleteFile = (id: string, path: string, recursive: boolean) => sandboxClient.deleteSandboxFile(create(DeleteSandboxFileRequestSchema, { id, path, recursive }))

// What stays when a sandbox ends (#451).
export const listTemplates = async () => (await sandboxClient.listSandboxTemplates(create(ListSandboxTemplatesRequestSchema))).templates
/** With its output. */
export const getTemplate = async (id: string) => (await sandboxClient.getSandboxTemplate(create(GetSandboxTemplateRequestSchema, { id }))).template
/** It answers at once, and `getTemplate` says how it goes. */
export const buildTemplate = async (input: MessageInitShape<typeof BuildSandboxTemplateRequestSchema>) => (await sandboxClient.buildSandboxTemplate(create(BuildSandboxTemplateRequestSchema, input))).template
export const deleteTemplate = (projectId: string, name: string) => sandboxClient.deleteSandboxTemplate(create(DeleteSandboxTemplateRequestSchema, { projectId, name }))
export const listPools = async () => (await sandboxClient.listSandboxPools(create(ListSandboxPoolsRequestSchema))).pools
export const setPool = (projectId: string, template: string, size: number) => sandboxClient.setSandboxPool(create(SetSandboxPoolRequestSchema, { pool: { projectId, template, size } }))
export const listSnapshots = async () => (await sandboxClient.listSandboxSnapshots(create(ListSandboxSnapshotsRequestSchema))).snapshots
export const deleteSnapshot = (id: string) => sandboxClient.deleteSandboxSnapshot(create(DeleteSandboxSnapshotRequestSchema, { id }))
export const listVolumes = async () => (await sandboxClient.listSandboxVolumes(create(ListSandboxVolumesRequestSchema))).volumes
export const createVolume = (input: MessageInitShape<typeof CreateSandboxVolumeRequestSchema>) => sandboxClient.createSandboxVolume(create(CreateSandboxVolumeRequestSchema, input))
export const deleteVolume = (id: string) => sandboxClient.deleteSandboxVolume(create(DeleteSandboxVolumeRequestSchema, { id }))
export const listPolicies = async () => (await sandboxClient.listSandboxPolicies(create(ListSandboxPoliciesRequestSchema))).policies

/** Only the ones of all the projects: the page does not write the others. */
export const setPolicy = (policy: MessageInitShape<typeof SandboxPolicySchema>) => sandboxClient.setSandboxPolicy(create(SetSandboxPolicyRequestSchema, { policy }))
export const listApprovals = async () => (await sandboxClient.listSandboxApprovals(create(ListSandboxApprovalsRequestSchema))).approvals
export const answerApproval = (id: string, approve: boolean) => sandboxClient.answerSandboxApproval(create(AnswerSandboxApprovalRequestSchema, { id, approve }))
export const getLimits = async () => (await sandboxClient.getSandboxLimits(create(GetSandboxLimitsRequestSchema))).limits
export const setLimits = (limits: MessageInitShape<typeof SandboxLimitsSchema>) => sandboxClient.setSandboxLimits(create(SetSandboxLimitsRequestSchema, { limits }))
/** Of the last 30 days. */
export const listUsage = async (by: string) => (await sandboxClient.listSandboxUsage(create(ListSandboxUsageRequestSchema, { by }))).usage

// The models that the sandboxes use without their key (#486).
export const listModels = async () => (await sandboxClient.listSandboxModels(create(ListSandboxModelsRequestSchema))).models
/** It is saved also when the provider refuses the key: its state says so. */
export const connectModel = async (input: MessageInitShape<typeof ConnectSandboxModelRequestSchema>) => (await sandboxClient.connectSandboxModel(create(ConnectSandboxModelRequestSchema, input))).model
export const changeModelKey = async (id: string, key: string) => (await sandboxClient.changeSandboxModel(create(ChangeSandboxModelRequestSchema, { id, key }))).model
export const disconnectModel = (id: string) => sandboxClient.disconnectSandboxModel(create(DisconnectSandboxModelRequestSchema, { id }))
/** With the limit 0, it goes away. */
export const setBudget = (modelId: string, budget: MessageInitShape<typeof SandboxModelBudgetSchema>) => sandboxClient.setSandboxModelBudget(create(SetSandboxModelBudgetRequestSchema, { modelId, budget }))
export const setPrices = (modelId: string, prices: MessageInitShape<typeof SandboxModelPriceSchema>[]) => sandboxClient.setSandboxModelPrices(create(SetSandboxModelPricesRequestSchema, { modelId, prices }))
/** Of the last 14 days. */
export const listModelUsage = async (modelId: string, by: string) => (await sandboxClient.listSandboxModelUsage(create(ListSandboxModelUsageRequestSchema, { modelId, by }))).usage

/** The contents go in HTTP, with the session of the person. */
async function file(id: string, path: string, init: RequestInit, extra = '') {
  const response = await fetch(`/api/sandboxes/${encodeURIComponent(id)}/files?path=${encodeURIComponent(path)}${extra}`, { ...init, headers: { Authorization: `Bearer ${sessionStore.getToken() ?? ''}` } })
  if (response.ok) return response
  const text = (await response.text()).trim()
  let message = text
  try {
    message = (JSON.parse(text) as { message?: string }).message ?? text
  } catch {
    /* it is plain text */
  }
  throw new Error(message || 'empty answer')
}

/** Without `replace`, the server refuses if there is already one: the list can be old. */
export const uploadFile = (id: string, path: string, body: File, { replace = false, signal }: { replace?: boolean; signal?: AbortSignal } = {}) => file(id, path, { method: 'PUT', body, signal }, replace ? '' : '&new=1')

export async function downloadFile(id: string, path: string, name: string, signal: AbortSignal) {
  const address = URL.createObjectURL(await (await file(id, path, { signal })).blob())
  const link = document.createElement('a')
  link.href = address
  link.download = name
  link.click()
  URL.revokeObjectURL(address)
}
