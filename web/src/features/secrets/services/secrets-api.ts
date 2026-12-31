import { create } from '@bufbuild/protobuf'
import { teamClient } from '../../../api/clients'
import { CheckSecretStoreRequestSchema, DeleteSecretStoreRequestSchema, ListSecretStoresRequestSchema, RedeploySecretStoreAppsRequestSchema, SaveSecretStoreRequestSchema, SecretStoreSchema } from '../../../gen/v1/team_pb'

export const listStores = async (withApps = false) => (await teamClient.listSecretStores(create(ListSecretStoresRequestSchema, { withApps }))).stores

export type StoreAccess = Partial<Record<'address' | 'roleId' | 'secretId' | 'jwtRole' | 'jwtAudience' | 'region' | 'accessKeyId' | 'secretAccessKey', string>>

/** The server enters the store first, and saves nothing if it cannot. */
export const connectStore = (name: string, kind: string, access: StoreAccess) =>
  teamClient.saveSecretStore(create(SaveSecretStoreRequestSchema, { store: create(SecretStoreSchema, { name, kind }), check: true, ...access }))

/** Without a path it only enters. */
export const checkStore = (name: string) => teamClient.checkSecretStore(create(CheckSecretStoreRequestSchema, { name }))

export const redeployApps = (name: string) => teamClient.redeploySecretStoreApps(create(RedeploySecretStoreAppsRequestSchema, { name }))

/** The page has already said which apps use it. */
export const disconnectStore = (name: string) => teamClient.deleteSecretStore(create(DeleteSecretStoreRequestSchema, { name, force: true }))
