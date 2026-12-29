import { create } from '@bufbuild/protobuf'
import { agentClient } from '../../../api/clients'
import {
  CleanNodeImagesRequestSchema,
  GetNodeImageCleanupRequestSchema,
  ListNodeImageCleanupsRequestSchema,
  SetNodeImageCleanupRequestSchema,
  type ImageCleanup,
} from '../../../gen/v1/agent_pb'

/** Without `listId` it asks for the list. The node answers later: see `getCleanup`. */
export async function startCleanup(nodeId: string, listId = ''): Promise<ImageCleanup> {
  const { cleanup } = await agentClient.cleanNodeImages(create(CleanNodeImagesRequestSchema, { nodeId, listId, listOnly: !listId }))
  if (!cleanup) throw new Error('empty answer')
  return cleanup
}

export async function getCleanup(id: string): Promise<ImageCleanup> {
  const { cleanup } = await agentClient.getNodeImageCleanup(create(GetNodeImageCleanupRequestSchema, { id }))
  if (!cleanup) throw new Error('empty answer')
  return cleanup
}

/** Newest first. */
export async function listCleanups(nodeId: string): Promise<ImageCleanup[]> {
  return (await agentClient.listNodeImageCleanups(create(ListNodeImageCleanupsRequestSchema, { nodeId }))).cleanups
}

export async function setAutomaticCleanup(nodeId: string, automatic: boolean): Promise<void> {
  await agentClient.setNodeImageCleanup(create(SetNodeImageCleanupRequestSchema, { nodeId, automatic }))
}
