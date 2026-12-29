import { opsFetch } from '../../ops/services/ops-api'

/** The key of `owner`, which is apps/<id> or compose/<id>: internal/api/deploy_key.go (#328). */
const path = (owner: string) => `/${owner}/deploy-key`

/** The public part of the key, or '' without one. */
export async function getDeployKey(owner: string) {
  try {
    return (await opsFetch<{ public_key: string }>(path(owner))).public_key
  } catch (cause) {
    if (cause instanceof Error && cause.message === 'not found') return ''
    throw cause
  }
}

/** Makes a new key. The one before stops working. */
export const createDeployKey = async (owner: string) => (await opsFetch<{ public_key: string }>(path(owner), { method: 'POST' })).public_key

export const deleteDeployKey = (owner: string) => opsFetch(path(owner), { method: 'DELETE' })
