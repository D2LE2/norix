import { create } from '@bufbuild/protobuf'
import { opsFetch } from '../../ops/services/ops-api'
import { agentClient } from '../../../api/clients'
import {
  CloseNodeShellRequestSchema,
  CordonNodeRequestSchema,
  CreateJoinTokenRequestSchema,
  DeleteNodeRequestSchema,
  DrainNodeRequestSchema,
  GetNodeShellFeaturesRequestSchema,
  ListNodesRequestSchema,
  OpenNodeShellRequestSchema,
  RevokeNodeTokenRequestSchema,
  RotateNodeTokenRequestSchema,
  SetNodeClientCertRequestSchema,
  UpdateNodeAgentRequestSchema,
  UpdateNodeScheduleRequestSchema,
  type Node,
} from '../../../gen/v1/agent_pb'

/** What has to leave a node before it can be removed (internal/db/node_page.go). */
export type NodeResource = {
  kind: 'app' | 'database' | 'compose'
  id: string
  project_id: string
  name: string
  status: string
  replicas: number
  memory_mb: number
  /** Its data is on this node: Norix does not move it. */
  stays: boolean
}

export async function listNodeResources(nodeId: string) {
  return (await opsFetch<{ resources: NodeResource[] }>(`/nodes/${encodeURIComponent(nodeId)}/resources`)).resources
}

export async function listNodes(): Promise<Node[]> {
  const response = await agentClient.listNodes(create(ListNodesRequestSchema, {}))
  return response.nodes
}

export async function createJoinToken(input: {
  nodeName?: string
  ttlSeconds?: bigint
}): Promise<{ token: string; expiresAt: string }> {
  const response = await agentClient.createJoinToken(create(CreateJoinTokenRequestSchema, {
    nodeName: input.nodeName ?? '',
    ttlSeconds: input.ttlSeconds ?? 3600n,
  }))
  return {
    token: response.token,
    expiresAt: response.expiresAt,
  }
}

export async function cordonNode(nodeId: string, cordoned: boolean): Promise<Node> {
  const response = await agentClient.cordonNode(create(CordonNodeRequestSchema, { nodeId, cordoned }))
  if (!response.node) throw new Error('empty answer')
  return response.node
}

export async function drainNode(nodeId: string, draining: boolean): Promise<{ node: Node; warnings: string[] }> {
  const response = await agentClient.drainNode(create(DrainNodeRequestSchema, { nodeId, draining }))
  if (!response.node) throw new Error('empty answer')
  return { node: response.node, warnings: response.warnings ?? [] }
}

export async function updateNodeSchedule(input: {
  nodeId: string
  role?: string
  zone?: string
  labels?: Record<string, string>
}): Promise<Node> {
  const response = await agentClient.updateNodeSchedule(create(UpdateNodeScheduleRequestSchema, {
    nodeId: input.nodeId,
    role: input.role ?? '',
    zone: input.zone ?? '',
    labels: input.labels ?? {},
  }))
  if (!response.node) throw new Error('empty answer')
  return response.node
}

export async function updateNodeAgent(input: {
  nodeId: string
  version?: string
}): Promise<Node> {
  const response = await agentClient.updateNodeAgent(create(UpdateNodeAgentRequestSchema, {
    nodeId: input.nodeId,
    version: input.version ?? '',
  }))
  if (!response.node) throw new Error('empty answer')
  return response.node
}

export async function rotateNodeToken(nodeId: string): Promise<{ node: Node }> {
  const response = await agentClient.rotateNodeToken(create(RotateNodeTokenRequestSchema, { nodeId }))
  if (!response.node) throw new Error('empty answer')
  return { node: response.node }
}

export async function revokeNodeToken(nodeId: string): Promise<Node> {
  const response = await agentClient.revokeNodeToken(create(RevokeNodeTokenRequestSchema, { nodeId }))
  if (!response.node) throw new Error('empty answer')
  return response.node
}

export async function deleteNode(nodeId: string): Promise<void> {
  await agentClient.deleteNode(create(DeleteNodeRequestSchema, { nodeId }))
}

export async function setNodeClientCert(nodeId: string, certificateSha256: string): Promise<Node> {
  const response = await agentClient.setNodeClientCert(create(SetNodeClientCertRequestSchema, {
    nodeId,
    certificateSha256,
  }))
  if (!response.node) throw new Error('empty answer')
  return response.node
}

export async function getNodeShellFeatures(): Promise<{
  enabled: boolean
  hostShellEnabled: boolean
  idleTtlSeconds: number
  maxSessionsPerNode: number
}> {
  const response = await agentClient.getNodeShellFeatures(create(GetNodeShellFeaturesRequestSchema, {}))
  return {
    enabled: response.enabled,
    hostShellEnabled: response.hostShellEnabled,
    idleTtlSeconds: response.idleTtlSeconds,
    maxSessionsPerNode: response.maxSessionsPerNode,
  }
}

export async function openNodeShell(input: {
  nodeId: string
  workloadId?: string
  mode?: string
  shell?: string
  cols?: number
  rows?: number
}): Promise<{ sessionId: string; websocketPath: string; expiresAt: string; mode: string }> {
  const response = await agentClient.openNodeShell(create(OpenNodeShellRequestSchema, {
    nodeId: input.nodeId,
    workloadId: input.workloadId ?? '',
    mode: input.mode ?? 'workload',
    shell: input.shell ?? '',
    cols: input.cols ?? 80,
    rows: input.rows ?? 24,
  }))
  return {
    sessionId: response.sessionId,
    websocketPath: response.websocketPath,
    expiresAt: response.expiresAt,
    mode: response.mode,
  }
}

export async function closeNodeShell(sessionId: string): Promise<void> {
  await agentClient.closeNodeShell(create(CloseNodeShellRequestSchema, { sessionId }))
}
