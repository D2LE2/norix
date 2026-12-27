import { opsFetch } from '../../ops/services/ops-api'

/** What has a deploy key: internal/api/deploy_key.go (#328). */
export type KeyOwner = { kind: 'apps' | 'compose'; id: string }

const path = ({ kind, id }: KeyOwner) => `/${kind}/${id}/deploy-key`

/** The public part of the key, or '' without one. */
export async function getDeployKey(owner: KeyOwner) {
  try {
    return (await opsFetch<{ public_key: string }>(path(owner))).public_key
  } catch (cause) {
    if (cause instanceof Error && cause.message === 'not found') return ''
    throw cause
  }
}

/** Makes a new key. The one before stops working. */
export const createDeployKey = async (owner: KeyOwner) => (await opsFetch<{ public_key: string }>(path(owner), { method: 'POST' })).public_key

export const deleteDeployKey = async (owner: KeyOwner) => void (await opsFetch(path(owner), { method: 'DELETE' }))
