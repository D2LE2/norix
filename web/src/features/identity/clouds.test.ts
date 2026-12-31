import { create } from '@bufbuild/protobuf'
import { WorkloadIdentitySchema } from '../../gen/v1/workload_pb'
import { audienceOf, awsPolicy, cloudOf, CLOUDS, googlePrincipal, validProvider, validRole, vaultCommands } from './clouds'

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg)
}

const identity = create(WorkloadIdentitySchema, { issuer: 'https://panel.example.com/oidc/o1', subject: 'org/o1/project/p1/environment/production/app/a1' })
const provider = 'projects/123/locations/global/workloadIdentityPools/norix/providers/panel'
for (const cloud of CLOUDS) assert(cloudOf(audienceOf(cloud, cloud === 'google' ? provider : 'https://api.example.com')) === cloud, cloud)
const { StringEquals } = JSON.parse(awsPolicy(identity)).Statement[0].Condition
assert(StringEquals['panel.example.com/oidc/o1:sub'] === identity.subject, 'the policy is only for one app')
assert(StringEquals['panel.example.com/oidc/o1:aud'] === 'sts.amazonaws.com', 'audience')
assert(googlePrincipal(provider, 'a1') === 'principal://iam.googleapis.com/projects/123/locations/global/workloadIdentityPools/norix/subject/a1', 'principal')
assert(vaultCommands(identity, 'my app').includes('auth/jwt/role/my-app role_type'), 'a name that Vault accepts')
assert(validRole('arn:aws:iam::123456789012:role/web') && !validRole('arn:aws:iam::ACCOUNT:role/web') && !validRole('web'), 'role')
assert(validProvider(provider) && !validProvider('norix'), 'provider')

console.log('clouds.test.ts ok')
