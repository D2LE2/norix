import { create } from '@bufbuild/protobuf'
import { teamClient } from '../../../api/clients'
import {
  AddTeamMemberRequestSchema,
  ListTeamMembersRequestSchema,
  CreateTeamRequestSchema,
  GetTeamUsageRequestSchema,
  ListSSOProvidersRequestSchema,
  ListTeamsRequestSchema,
  SetTeamQuotaRequestSchema,
  TeamQuotaSchema,
  UpsertSSOProviderRequestSchema,
  EnableTOTPRequestSchema,
  VerifyTOTPRequestSchema,
  SSOProviderSchema,
  ListOrganizationSharedVariablesRequestSchema,
  UpsertOrganizationSharedVariableRequestSchema,
  DeleteOrganizationSharedVariableRequestSchema,
  ListTeamSharedVariablesRequestSchema,
  UpsertTeamSharedVariableRequestSchema,
  DeleteTeamSharedVariableRequestSchema,
  GetSharedVariableUsageStatsRequestSchema,
} from '../../../gen/v1/team_pb'
import { sessionStore } from '../../auth/services/session'

export type TeamItem = {
  id: string
  name: string
  slug: string
  isDefault: boolean
}

export type TeamQuotaItem = {
  teamId: string
  maxCpu: number
  maxMemoryMb: bigint
  maxDiskGb: bigint
  maxSandboxes: number
  maxPreviews: number
  maxWorkloads: number
  maxReplicas: number
}

export type TeamMemberItem = {
  userId: string
  email: string
  name: string
  role: string
}

export type TeamUsageItem = {
  teamId: string
  cpuUsed: number
  memoryMbUsed: bigint
  diskGbUsed: bigint
  sandboxesUsed: number
  previewsUsed: number
  workloadsUsed: number
  replicasUsed: number
}

export async function listTeams(): Promise<TeamItem[]> {
  const response = await teamClient.listTeams(create(ListTeamsRequestSchema, {}))
  return response.teams.map((team) => ({
    id: team.id,
    name: team.name,
    slug: team.slug,
    isDefault: team.isDefault,
  }))
}

export async function createTeam(name: string, slug: string) {
  const response = await teamClient.createTeam(create(CreateTeamRequestSchema, { name, slug }))
  return response.team
}

export async function addTeamMember(teamId: string, userEmail: string, role: string) {
  const response = await teamClient.addTeamMember(create(AddTeamMemberRequestSchema, { teamId, userEmail, role }))
  return response.member
}

export async function listTeamMembers(teamId: string): Promise<TeamMemberItem[]> {
  const response = await teamClient.listTeamMembers(create(ListTeamMembersRequestSchema, { teamId }))
  return response.members.map((member) => ({
    userId: member.userId,
    email: member.email,
    name: member.name,
    role: member.role,
  }))
}

export async function setTeamQuota(quota: TeamQuotaItem) {
  const response = await teamClient.setTeamQuota(create(SetTeamQuotaRequestSchema, {
    quota: create(TeamQuotaSchema, {
      teamId: quota.teamId,
      maxCpu: quota.maxCpu,
      maxMemoryMb: quota.maxMemoryMb,
      maxDiskGb: quota.maxDiskGb,
      maxSandboxes: quota.maxSandboxes,
      maxPreviews: quota.maxPreviews,
      maxWorkloads: quota.maxWorkloads,
      maxReplicas: quota.maxReplicas,
    }),
  }))
  return response.quota
}

export async function getTeamUsage(teamId: string): Promise<{ usage: TeamUsageItem; quota: TeamQuotaItem }> {
  const response = await teamClient.getTeamUsage(create(GetTeamUsageRequestSchema, { teamId }))
  const usage = response.usage!
  const quota = response.quota!
  return {
    usage: {
      teamId: usage.teamId,
      cpuUsed: usage.cpuUsed,
      memoryMbUsed: usage.memoryMbUsed,
      diskGbUsed: usage.diskGbUsed,
      sandboxesUsed: usage.sandboxesUsed,
      previewsUsed: usage.previewsUsed,
      workloadsUsed: usage.workloadsUsed,
      replicasUsed: usage.replicasUsed,
    },
    quota: {
      teamId: quota.teamId,
      maxCpu: quota.maxCpu,
      maxMemoryMb: quota.maxMemoryMb,
      maxDiskGb: quota.maxDiskGb,
      maxSandboxes: quota.maxSandboxes,
      maxPreviews: quota.maxPreviews,
      maxWorkloads: quota.maxWorkloads,
      maxReplicas: quota.maxReplicas,
    },
  }
}

export async function listSSOProviders() {
  const response = await teamClient.listSSOProviders(create(ListSSOProvidersRequestSchema, {}))
  return response.providers
}

export async function upsertSSOProvider(input: {
  id?: string
  name: string
  kind: string
  issuerUrl: string
  clientId: string
  enabled: boolean
  clientSecret?: string
  metadata?: Record<string, string>
}) {
  const response = await teamClient.upsertSSOProvider(create(UpsertSSOProviderRequestSchema, {
    provider: create(SSOProviderSchema, {
      id: input.id ?? '',
      name: input.name,
      kind: input.kind,
      issuerUrl: input.issuerUrl,
      clientId: input.clientId,
      enabled: input.enabled,
      metadata: input.metadata ?? {},
    }),
    clientSecret: input.clientSecret ?? '',
  }))
  return response.provider
}

export async function enableTOTP(currentCode = '') {
  return teamClient.enableTOTP(create(EnableTOTPRequestSchema, { currentCode }))
}

export async function verifyTOTP(code: string) {
  return teamClient.verifyTOTP(create(VerifyTOTPRequestSchema, { code }))
}

export function auditExportUrl(format: 'json' | 'csv' = 'json') {
  const base = import.meta.env.VITE_NORIX_API_URL ?? ''
  const token = sessionStore.getToken()
  const path = `/api/ops/audit/export?format=${format}`
  return { url: `${base}${path}`, token }
}

export function usageExportUrl(format: 'json' | 'csv' = 'json') {
  const base = import.meta.env.VITE_NORIX_API_URL ?? ''
  const path = `/api/ops/usage/export?format=${format}`
  return { url: `${base}${path}`, token: sessionStore.getToken() }
}

export type SharedVariableItem = {
  key: string
  value: string
  isSecret: boolean
}

export async function listOrganizationSharedVariables(): Promise<SharedVariableItem[]> {
  const response = await teamClient.listOrganizationSharedVariables(
    create(ListOrganizationSharedVariablesRequestSchema, {}),
  )
  return response.entries.map((entry) => ({
    key: entry.key,
    value: entry.value,
    isSecret: entry.isSecret,
  }))
}

export async function upsertOrganizationSharedVariable(
  key: string,
  value: string,
  isSecret: boolean,
) {
  const response = await teamClient.upsertOrganizationSharedVariable(
    create(UpsertOrganizationSharedVariableRequestSchema, { key, value, isSecret }),
  )
  return response.entry
}

export async function deleteOrganizationSharedVariable(key: string) {
  await teamClient.deleteOrganizationSharedVariable(
    create(DeleteOrganizationSharedVariableRequestSchema, { key }),
  )
}

export async function listTeamSharedVariables(teamId: string): Promise<SharedVariableItem[]> {
  const response = await teamClient.listTeamSharedVariables(
    create(ListTeamSharedVariablesRequestSchema, { teamId }),
  )
  return response.entries.map((entry) => ({
    key: entry.key,
    value: entry.value,
    isSecret: entry.isSecret,
  }))
}

export async function upsertTeamSharedVariable(
  teamId: string,
  key: string,
  value: string,
  isSecret: boolean,
) {
  const response = await teamClient.upsertTeamSharedVariable(
    create(UpsertTeamSharedVariableRequestSchema, { teamId, key, value, isSecret }),
  )
  return response.entry
}

export async function deleteTeamSharedVariable(teamId: string, key: string) {
  await teamClient.deleteTeamSharedVariable(
    create(DeleteTeamSharedVariableRequestSchema, { teamId, key }),
  )
}

export type SharedVariableUsageStats = {
  keysByScope: Record<string, number>
  totalKeys: number
  totalRefs: number
  appsWithRefs: number
  topKeysByRefCount: Array<{
    storeId: string
    scopeType: string
    key: string
    refCount: number
    isSecret: boolean
  }>
  unusedSharedKeys: Array<{
    storeId: string
    scopeType: string
    scopeId: string
    key: string
    isSecret: boolean
  }>
}

export async function getSharedVariableUsageStats(): Promise<SharedVariableUsageStats> {
  const response = await teamClient.getSharedVariableUsageStats(
    create(GetSharedVariableUsageStatsRequestSchema, {}),
  )
  const keysByScope: Record<string, number> = {}
  for (const [k, v] of Object.entries(response.keysByScope ?? {})) {
    keysByScope[k] = Number(v)
  }
  return {
    keysByScope,
    totalKeys: response.totalKeys,
    totalRefs: response.totalRefs,
    appsWithRefs: response.appsWithRefs,
    topKeysByRefCount: (response.topKeysByRefCount ?? []).map((item) => ({
      storeId: item.storeId,
      scopeType: item.scopeType,
      key: item.key,
      refCount: item.refCount,
      isSecret: item.isSecret,
    })),
    unusedSharedKeys: (response.unusedSharedKeys ?? []).map((item) => ({
      storeId: item.storeId,
      scopeType: item.scopeType,
      scopeId: item.scopeId,
      key: item.key,
      isSecret: item.isSecret,
    })),
  }
}
