import { create } from '@bufbuild/protobuf'
import { workloadClient } from '../../api/clients'
import { GetWorkloadIdentityRequestSchema, RotateIdentityKeysRequestSchema, SetWorkloadIdentityRequestSchema } from '../../gen/v1/workload_pb'

export const getIdentity = async (workloadId: string) => (await workloadClient.getWorkloadIdentity(create(GetWorkloadIdentityRequestSchema, { workloadId }))).identity

/** An empty audience takes the token away. */
export const setIdentity = (workloadId: string, audience: string) => workloadClient.setWorkloadIdentity(create(SetWorkloadIdentityRequestSchema, { workloadId, audience }))

export const rotateKeys = () => workloadClient.rotateIdentityKeys(create(RotateIdentityKeysRequestSchema))
