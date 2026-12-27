import { create } from '@bufbuild/protobuf'
import { sandboxClient } from '../../../api/clients'
import {
  CreateSandboxRequestSchema,
  DestroySandboxRequestSchema,
  ListSandboxesRequestSchema,
  type Sandbox,
} from '../../../gen/v1/sandbox_pb'

/** Sandboxes that can still be used, and if the server of the panel can start new ones. */
export async function listSandboxes(): Promise<{ sandboxes: Sandbox[]; available: boolean }> {
  const { sandboxes, available } = await sandboxClient.listSandboxes(create(ListSandboxesRequestSchema, {}))
  return {
    available,
    // `warm-`: prepared in advance by the panel, nobody asked for them yet.
    sandboxes: sandboxes.filter((item) => !['destroyed', 'expired'].includes(item.status) && !item.name.startsWith('warm-')),
  }
}

export async function createSandbox(input: { projectId: string; name: string; template: string; ttlSeconds: number }): Promise<Sandbox> {
  const response = await sandboxClient.createSandbox(create(CreateSandboxRequestSchema, input))
  if (!response.sandbox) throw new Error('empty answer')
  return response.sandbox
}

export async function destroySandbox(id: string): Promise<void> {
  await sandboxClient.destroySandbox(create(DestroySandboxRequestSchema, { id }))
}
