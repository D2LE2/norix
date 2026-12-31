import type { WorkloadIdentity } from '../../gen/v1/workload_pb'

export type Cloud = 'aws' | 'google' | 'vault' | 'other'
export const CLOUDS: Cloud[] = ['aws', 'google', 'vault', 'other']

/** Where a container has its token (internal/db/identity.go). */
export const TOKEN_FILE = '/var/run/norix/identity/token'
export const AWS_VARIABLES = ['AWS_ROLE_ARN', 'AWS_WEB_IDENTITY_TOKEN_FILE'] as const

const AWS = 'sts.amazonaws.com'
const GOOGLE = '//iam.googleapis.com/'
const VAULT = 'vault'

export const validRole = (text: string) => /^arn:aws[\w-]*:iam::\d{12}:role\/\S+$/.test(text)
export const validProvider = (text: string) => /^projects\/\d+\/locations\/global\/workloadIdentityPools\/[\w-]+\/providers\/[\w-]+$/.test(text)
export const validAudience = (text: string) => /^[!-~]{1,500}$/.test(text)

/** For whom the token is. `answer` is what the person wrote for that cloud. */
export const audienceOf = (cloud: Cloud, answer: string) => ({ aws: AWS, google: GOOGLE + answer, vault: VAULT, other: answer })[cloud]

export function cloudOf(audience: string): Cloud {
  if (audience === AWS) return 'aws'
  if (audience === VAULT) return 'vault'
  return audience.startsWith(GOOGLE) ? 'google' : 'other'
}

/** Only this app can use the role: without `sub`, any app of the organization could. */
export function awsPolicy({ issuer, subject }: WorkloadIdentity) {
  const provider = issuer.replace(/^https:\/\//, '')
  return JSON.stringify({
    Version: '2012-10-17',
    Statement: [{
      Effect: 'Allow',
      Principal: { Federated: `arn:aws:iam::ACCOUNT:oidc-provider/${provider}` },
      Action: 'sts:AssumeRoleWithWebIdentity',
      Condition: { StringEquals: { [`${provider}:aud`]: AWS, [`${provider}:sub`]: subject } },
    }],
  }, null, 2)
}

export const googlePrincipal = (provider: string, appId: string) => `principal:${GOOGLE}${provider.replace(/\/providers\/.*$/, '')}/subject/${appId}`

export const googleFile = (provider: string) => `gcloud iam workload-identity-pools create-cred-config \\
  ${provider} \\
  --service-account=my-app@my-project.iam.gserviceaccount.com \\
  --credential-source-file=${TOKEN_FILE} --output-file=google.json`

export const vaultCommands = ({ issuer, subject }: WorkloadIdentity, appName: string) => `vault auth enable jwt
vault write auth/jwt/config oidc_discovery_url="${issuer}"
vault write auth/jwt/role/${appName.replace(/[^\w-]+/g, '-')} role_type=jwt user_claim=sub \\
  bound_audiences=${VAULT} bound_subject="${subject}" token_policies=my-policy`
