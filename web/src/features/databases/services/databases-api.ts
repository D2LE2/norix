import { create } from '@bufbuild/protobuf'
import { databaseClient } from '../../../api/clients'
import {
  BackupManagedDatabaseRequestSchema,
  CreateManagedDatabaseRequestSchema,
  DeleteManagedDatabaseBackupRequestSchema,
  DeleteManagedDatabaseRequestSchema,
  GetManagedDatabaseRequestSchema,
  ListManagedDatabasesRequestSchema,
  ManagedDatabaseEngine,
  RestoreManagedDatabaseRequestSchema,
  RevealManagedDatabaseUriRequestSchema,
  SetManagedDatabaseBackupsRequestSchema,
  type ManagedDatabase,
  type ManagedDatabaseOperation,
} from '../../../gen/v1/database_pb'

export async function listManagedDatabases(projectId = ''): Promise<ManagedDatabase[]> {
  const response = await databaseClient.listManagedDatabases(
    create(ListManagedDatabasesRequestSchema, { projectId }),
  )
  return response.databases
}

export async function getManagedDatabase(
  id: string,
): Promise<{ database: ManagedDatabase; operations: ManagedDatabaseOperation[] }> {
  const response = await databaseClient.getManagedDatabase(
    create(GetManagedDatabaseRequestSchema, { id }),
  )
  if (!response.database) throw new Error('empty answer')
  return { database: response.database, operations: response.operations }
}

/** Both only start the operation: the agent runs it, and its end is in the operations. */
export async function backupManagedDatabase(id: string) {
  await databaseClient.backupManagedDatabase(create(BackupManagedDatabaseRequestSchema, { id }))
}

export async function restoreManagedDatabase(id: string, backupId: string) {
  await databaseClient.restoreManagedDatabase(
    create(RestoreManagedDatabaseRequestSchema, { id, backupId }),
  )
}

/** An empty schedule stops the automatic backups. */
export async function setManagedDatabaseBackups(id: string, schedule: string, keep: number) {
  await databaseClient.setManagedDatabaseBackups(
    create(SetManagedDatabaseBackupsRequestSchema, { id, schedule, keep }),
  )
}

export async function deleteManagedDatabaseBackup(id: string, backupId: string) {
  await databaseClient.deleteManagedDatabaseBackup(
    create(DeleteManagedDatabaseBackupRequestSchema, { id, backupId }),
  )
}

export async function revealManagedDatabaseUri(id: string): Promise<string> {
  const response = await databaseClient.revealManagedDatabaseUri(
    create(RevealManagedDatabaseUriRequestSchema, { id }),
  )
  return response.connectionUri
}

export async function createManagedDatabase(input: {
  projectId: string
  environmentId: string
  name: string
  engine: ManagedDatabaseEngine
  /** Five fields of crontab in UTC. Empty: no automatic backups. */
  backupSchedule: string
}): Promise<ManagedDatabase> {
  const response = await databaseClient.createManagedDatabase(
    create(CreateManagedDatabaseRequestSchema, {
      projectId: input.projectId,
      environmentId: input.environmentId,
      name: input.name,
      engine: input.engine,
      backupSchedule: input.backupSchedule,
    }),
  )
  if (!response.database) throw new Error('empty answer')
  return response.database
}

export async function deleteManagedDatabase(id: string): Promise<ManagedDatabase | null> {
  const response = await databaseClient.deleteManagedDatabase(
    create(DeleteManagedDatabaseRequestSchema, { id }),
  )
  return response.database ?? null
}
