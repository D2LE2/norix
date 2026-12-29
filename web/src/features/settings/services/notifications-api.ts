import { create } from '@bufbuild/protobuf'
import { projectClient } from '../../../api/clients'
import {
  DeleteNotificationChannelRequestSchema,
  ListNotificationChannelsRequestSchema,
  TestNotificationChannelRequestSchema,
  UpsertNotificationChannelRequestSchema,
} from '../../../gen/v1/workload_pb'

export type ChannelInput = {
  /** Empty: a new one. */
  id: string
  /** Empty: every project. */
  projectId: string
  name: string
  kind: string
  /** Empty: the one that it has. */
  target: string
  events: string[]
  enabled: boolean
}

/** Every channel of the organization, and whether the panel can send email. */
export const listChannels = () => projectClient.listNotificationChannels(create(ListNotificationChannelsRequestSchema, {}))

export async function saveChannel(input: ChannelInput) {
  const { channel } = await projectClient.upsertNotificationChannel(create(UpsertNotificationChannelRequestSchema, input))
  if (!channel) throw new Error('empty answer')
  return channel
}

/** Sends a message now. It throws the reason when it does not arrive. */
export const testChannel = (id: string) => projectClient.testNotificationChannel(create(TestNotificationChannelRequestSchema, { id }))

export const deleteChannel = (id: string) => projectClient.deleteNotificationChannel(create(DeleteNotificationChannelRequestSchema, { id }))
