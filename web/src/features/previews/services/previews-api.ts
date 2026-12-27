import { create } from '@bufbuild/protobuf'
import { previewClient } from '../../../api/clients'
import {
  ListPreviewsRequestSchema,
  PRPreviewSchema,
  UpsertPreviewRequestSchema,
  type ListPreviewsResponse,
  type PRPreview,
} from '../../../gen/v1/preview_pb'

export async function listPreviews(): Promise<ListPreviewsResponse> {
  const response = await previewClient.listPreviews(create(ListPreviewsRequestSchema, {}))
  return { ...response, previews: response.previews.filter((item) => item.status !== 'destroyed') }
}

/** The API has no delete of its own: this status also deletes the app (#292). */
export async function deletePreview({ projectId, repo, prNumber }: PRPreview): Promise<void> {
  await previewClient.upsertPreview(create(UpsertPreviewRequestSchema, {
    preview: create(PRPreviewSchema, { projectId, repo, prNumber, status: 'destroyed' }),
  }))
}
