import { create, type MessageInitShape } from '@bufbuild/protobuf'
import { createClient } from '@connectrpc/connect'
import { transport } from '../../../api/clients'
import { JobSchema, JobService, type Job, type JobRun } from '../../../gen/v1/job_pb'

// Here and not with the other clients, so that the first page does not download it.
const jobClient = createClient(JobService, transport)

export type JobInput = MessageInitShape<typeof JobSchema>

function found<T>(value: T | undefined): T {
  if (!value) throw new Error('empty answer')
  return value
}

export const getJob = async (id: string): Promise<Job> => found((await jobClient.getJob({ id })).job)
export const listJobs = async (): Promise<Job[]> => (await jobClient.listJobs({})).jobs
export const listJobRuns = async (jobId: string): Promise<JobRun[]> => (await jobClient.listJobRuns({ jobId })).runs
export const getJobRun = (id: string) => jobClient.getJobRun({ id })
export const getJobTimes = async (schedule: string, timeZone: string) => (await jobClient.getJobTimes({ schedule, timeZone })).times
export const createJob = async (job: JobInput, variables: Record<string, string>) => found((await jobClient.createJob({ job: create(JobSchema, job), variables })).job)
export const runJob = async (id: string) => found((await jobClient.runJob({ id })).run)
export const deleteJob = async (id: string) => { await jobClient.deleteJob({ id }) }

/** Changes only what `patch` has. In the variables, an empty value deletes. */
export const updateJob = async (job: Job, patch: JobInput, variables: Record<string, string> = {}) =>
  found((await jobClient.updateJob({ job: { ...job, lastRun: undefined, ...patch } as JobInput, variables })).job)
