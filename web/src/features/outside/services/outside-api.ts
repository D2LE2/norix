import { create } from '@bufbuild/protobuf'
import { auditClient, metricsClient } from '../../../api/clients'
import { AuditSinkSchema, DeleteAuditSinkRequestSchema, ListAuditEventsRequestSchema, ListAuditSinksRequestSchema, SaveAuditSinkRequestSchema, type AuditSink } from '../../../gen/v1/audit_pb'
import { DeleteLogDrainRequestSchema, ListLogDrainsRequestSchema, LogDrainSchema, SaveLogDrainRequestSchema, type LogDrain } from '../../../gen/v1/metrics_pb'
import { listProjects, listWorkloads } from '../../projects/services/projects-api'

export const listDrains = async () => (await metricsClient.listLogDrains(create(ListLogDrainsRequestSchema))).drains

export type NewDrain = Pick<LogDrain, 'name' | 'kind' | 'projectId' | 'workloadId' | 'logs' | 'metrics' | 'traces' | 'sandboxes' | 'sandboxTraces'>

/** Returns the key of the signature, only for a server of the person. */
export const addDrain = async (drain: NewDrain, address: string, headers: Record<string, string>) =>
  (await metricsClient.saveLogDrain(create(SaveLogDrainRequestSchema, { drain: create(LogDrainSchema, { ...drain, enabled: true }), address, headers }))).signingSecret

export const setDrainEnabled = (drain: LogDrain, enabled: boolean) =>
  metricsClient.saveLogDrain(create(SaveLogDrainRequestSchema, { drain: { ...drain, enabled } }))

export const deleteDrain = (id: string) => metricsClient.deleteLogDrain(create(DeleteLogDrainRequestSchema, { id }))

export type Place = { projectId: string; projectName: string; apps: { id: string; name: string }[] }

/** The projects with their apps, to choose and to name what a destination receives. */
export async function listPlaces(): Promise<Place[]> {
  const projects = await listProjects()
  return Promise.all(projects.map(async (project) => ({
    projectId: project.id, projectName: project.name, apps: (await listWorkloads(project.id)).map(({ id, name }) => ({ id, name })),
  })))
}

export const listAudit = (beforeId = 0n) => auditClient.listAuditEvents(create(ListAuditEventsRequestSchema, { beforeId }))

export const listSinks = async () => (await auditClient.listAuditSinks(create(ListAuditSinksRequestSchema))).sinks

export type SinkPlace = { address: string; bucket?: string; prefix?: string; accessKeyId?: string; secretAccessKey?: string }

export const addSink = async (name: string, kind: string, place: SinkPlace) =>
  (await auditClient.saveAuditSink(create(SaveAuditSinkRequestSchema, { sink: create(AuditSinkSchema, { name, kind, enabled: true }), ...place }))).signingSecret

/** Without an address the server keeps what it has, turns it on and tries again now. */
export const retrySink = (sink: AuditSink) => auditClient.saveAuditSink(create(SaveAuditSinkRequestSchema, { sink: { ...sink, enabled: true } }))

export const deleteSink = (id: string) => auditClient.deleteAuditSink(create(DeleteAuditSinkRequestSchema, { id }))
