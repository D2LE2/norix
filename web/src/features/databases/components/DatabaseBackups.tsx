import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { ManagedDatabase, ManagedDatabaseOperation } from '../../../gen/v1/database_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { BackupsHere, useDestination } from '../../ops/components/BackupsHere'
import { parseSchedule } from '../lib/backup-schedule'
import { dbStatus, sizeLabel, timeLabel } from '../lib/database-display'
import { planSentence } from '../lib/plan-sentence'
import {
  backupManagedDatabase,
  deleteManagedDatabaseBackup,
  restoreManagedDatabase,
  setManagedDatabaseBackups,
} from '../services/databases-api'
import { BackupPlanForm } from './BackupPlanForm'

const OPERATION_STATUS: Record<string, MessageKey> = {
  pending: 'databases.op.pending',
  running: 'databases.op.running',
  done: 'databases.op.done',
  failed: 'databases.op.failed',
  deleting: 'databases.op.deleting',
}

function operationKind(op: ManagedDatabaseOperation): MessageKey {
  if (op.kind === 'restore') return 'databases.op.restore'
  return op.scheduled ? 'databases.op.automatic' : 'databases.op.manual'
}

type Props = {
  database: ManagedDatabase
  operations: ManagedDatabaseOperation[]
  nodeName: string
  canMutate: boolean
  busy: boolean
  run: (action: () => Promise<unknown>) => Promise<void>
  refresh: () => Promise<void>
}

/** Backups of a database: the schedule, the history and what a person can do with each one (#522). */
export function DatabaseBackups({ database, operations, nodeName, canMutate, busy, run, refresh }: Props) {
  const { t, locale } = useLocale()
  const destination = useDestination()
  const [planOpen, setPlanOpen] = useState(false)
  const [restoreFrom, setRestoreFrom] = useState<ManagedDatabaseOperation | null>(null)
  const [toDelete, setToDelete] = useState<ManagedDatabaseOperation | null>(null)
  const ready = dbStatus(database) === 'ready'
  const plan = parseSchedule(database.backupSchedule)
  const good = operations.filter((op) => op.kind === 'backup' && op.status === 'done')
  // A later backup that works, also one by hand, ends the problem.
  const last = operations.find((op) => op.kind === 'backup' && (op.status === 'done' || op.status === 'failed'))
  const failed = plan.every !== 'off' && last?.scheduled && last.status === 'failed' ? last : null
  const backUp = () =>
    void run(async () => {
      await backupManagedDatabase(database.id)
      await refresh()
    })

  return (
    <>
      <BackupsHere destination={destination} canChange={canMutate} />
      <LayerCard
        title={t('databases.plan.heading')}
        description={
          <>
            {planSentence(plan, t, locale)}
            {plan.every === 'off' ? null : (
              <>
                {' '}
                {t('databases.plan.keeps', { count: String(database.backupKeep) })}
                {database.nextBackupAt ? ` ${t('databases.plan.next', { date: timeLabel(database.nextBackupAt, locale) })}` : null}
              </>
            )}
          </>
        }
      >
        {failed ? (
          <div role="alert" className="mb-4 rounded-lg bg-err-wash px-4 py-3 text-sm">
            <p className="font-[650]">{t('databases.plan.failedTitle')}</p>
            <p className="[overflow-wrap:anywhere]">{failed.error}</p>
            <p>{good[0] ? t('databases.plan.lastGood', { date: timeLabel(good[0].createdAt, locale) }) : t('databases.plan.noGood')}</p>
          </div>
        ) : null}
        {canMutate ? (
          <div className="flex flex-wrap gap-2">
            <Button type="button" disabled={busy || !ready} onClick={backUp}>{t('databases.backupNow')}</Button>
            <Button type="button" variant="outline" disabled={busy} onClick={() => setPlanOpen(true)}>
              {t(plan.every === 'off' ? 'databases.plan.set' : 'databases.plan.change')}
            </Button>
          </div>
        ) : null}
      </LayerCard>
      <LayerCard flush title={t('databases.backupsTitle')} description={destination?.source && good.length > 0 && !good.some((op) => op.remote) ? t('databases.backupsOnlyHere', { node: nodeName }) : undefined}>
        {operations.length === 0 ? (
          <p className="p-(--nx-pad) text-sm text-fg-dim">{t('databases.backupsEmpty')}</p>
        ) : (
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('databases.op.when')}</th>
                <th scope="col">{t('databases.op.kind')}</th>
                <th scope="col">{t('databases.op.result')}</th>
                <th scope="col">{t('databases.op.size')}</th>
                <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {operations.map((op) => (
                <tr key={op.id}>
                  <td className="nx-cell-primary">{timeLabel(op.createdAt, locale)}</td>
                  <td data-label={t('databases.op.kind')}>{t(operationKind(op))}</td>
                  <td data-label={t('databases.op.result')}>
                    <StatusBadge status={op.status === 'done' ? 'ok' : op.status === 'running' ? 'pending' : op.status} label={OPERATION_STATUS[op.status] ? t(OPERATION_STATUS[op.status]) : op.status} />
                    {op.error ? <p className="mt-1 text-sm text-err [overflow-wrap:anywhere]">{op.error}</p> : null}
                  </td>
                  <td data-label={t('databases.op.size')}>
                    {op.sizeBytes ? sizeLabel(op.sizeBytes) : '—'}
                    {op.remote ? ' (S3)' : ''}
                  </td>
                  <td className="nx-cell-actions">
                    {canMutate && op.kind === 'backup' && op.status === 'done' ? (
                      <div className="flex justify-end gap-2">
                        <Button type="button" size="sm" variant="outline" disabled={busy || !ready} onClick={() => setRestoreFrom(op)}>{t('databases.restore')}</Button>
                        <Button type="button" size="sm" variant="ghost" disabled={busy || dbStatus(database) === 'restoring'} onClick={() => setToDelete(op)}>{t('databases.deleteBackup')}</Button>
                      </div>
                    ) : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </LayerCard>

      <Dialog open={planOpen} onOpenChange={setPlanOpen}>
        <DialogContent>
          {planOpen ? (
            <BackupPlanForm
              name={database.name}
              schedule={database.backupSchedule}
              keep={database.backupKeep}
              save={(schedule, keep) => setManagedDatabaseBackups(database.id, schedule, keep)}
              onClose={() => setPlanOpen(false)}
              onSaved={async () => {
                setPlanOpen(false)
                await refresh()
              }}
            />
          ) : null}
        </DialogContent>
      </Dialog>

      <ConfirmDestructiveDialog
        open={restoreFrom !== null}
        onOpenChange={(open) => !open && setRestoreFrom(null)}
        title={t('databases.restoreTitle')}
        description={t('databases.restoreBody', {
          name: database.name,
          date: restoreFrom ? timeLabel(restoreFrom.createdAt, locale) : '',
        })}
        confirmText={database.name}
        actionLabel={t('databases.restore')}
        onConfirm={() => restoreManagedDatabase(database.id, restoreFrom?.id ?? '')}
        success={t('databases.restoreStarted')}
        onDone={refresh}
      />

      <ConfirmDestructiveDialog
        open={toDelete !== null}
        onOpenChange={(open) => !open && setToDelete(null)}
        title={t('databases.deleteBackupTitle')}
        description={
          <>
            {good.length === 1 ? <strong>{t('databases.deleteBackupOnly', { name: database.name })} </strong> : null}
            {t('databases.deleteBackupBody', { date: toDelete ? timeLabel(toDelete.createdAt, locale) : '' })}
          </>
        }
        actionLabel={t('databases.deleteBackup')}
        onConfirm={() => deleteManagedDatabaseBackup(database.id, toDelete?.id ?? '')}
        success={t('databases.deleteBackupStarted')}
        onDone={refresh}
      />
    </>
  )
}
