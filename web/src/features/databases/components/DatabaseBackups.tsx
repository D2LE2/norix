import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { ManagedDatabase, ManagedDatabaseOperation } from '../../../gen/v1/database_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { localTime, parseSchedule, toSchedule, weekday, type BackupPlan } from '../lib/backup-schedule'
import { dbStatus, sizeLabel, timeLabel } from '../lib/database-display'
import {
  backupManagedDatabase,
  deleteManagedDatabaseBackup,
  restoreManagedDatabase,
  setManagedDatabaseBackups,
} from '../services/databases-api'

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
      <LayerCard flush title={t('databases.backupsTitle')} description={good.length > 0 && !good.some((op) => op.remote) ? t('databases.backupsOnlyHere', { node: nodeName }) : undefined}>
        {operations.length === 0 ? (
          <p className="px-5 py-6 text-sm text-fg-dim">{t('databases.backupsEmpty')}</p>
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
            <PlanForm
              database={database}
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

type Translate = ReturnType<typeof useLocale>['t']

function planSentence(plan: BackupPlan, t: Translate, locale: string): string {
  switch (plan.every) {
    case 'off':
      return t('databases.plan.offText')
    case 'hour':
      return t('databases.plan.hourText')
    case 'day':
      return t('databases.plan.dayText', { time: plan.time })
    case 'week':
      return t('databases.plan.weekText', { day: weekday(plan.day, locale), time: plan.time })
    case 'custom':
      return t('databases.plan.customText', { cron: plan.cron })
  }
}

function PlanForm({
  database,
  onClose,
  onSaved,
}: {
  database: ManagedDatabase
  onClose: () => void
  onSaved: () => Promise<void>
}) {
  const { t, locale, apiError } = useLocale()
  const saved = parseSchedule(database.backupSchedule)
  const [plan, setPlan] = useState<BackupPlan>(saved)
  const [keep, setKeep] = useState(String(database.backupKeep || 7))
  const [errors, setErrors] = useState<{ time?: string; keep?: string; save?: string }>({})
  const [saving, setSaving] = useState(false)
  const timed = plan.every === 'day' || plan.every === 'week'
  const on = plan.every !== 'off'

  async function save(event: FormEvent) {
    event.preventDefault()
    const count = Number(keep)
    const found = {
      time: timed && !plan.time ? t('databases.plan.timeError') : undefined,
      keep: on && !(Number.isInteger(count) && count >= 1 && count <= 100) ? t('databases.plan.keepError') : undefined,
    }
    setErrors(found)
    if (found.time || found.keep) return
    setSaving(true)
    try {
      await setManagedDatabaseBackups(database.id, toSchedule(plan), on ? count : 0)
    } catch (cause) {
      setErrors({ save: apiError(cause) })
      setSaving(false)
      return
    }
    toast.success(t(on ? 'databases.plan.saved' : 'databases.plan.removed'))
    await onSaved().catch((cause) => toast.error(apiError(cause)))
  }

  return (
    <form className="flex flex-col gap-4" noValidate onSubmit={(event) => void save(event)}>
      <DialogHeader>
        <DialogTitle>{t('databases.plan.title', { name: database.name })}</DialogTitle>
        <DialogDescription>{t('databases.plan.body')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('databases.plan.when')}>
        {(field) => (
          <FormSelect
            id={field.id}
            className="w-full"
            value={plan.every}
            onValueChange={(every) => setPlan({ ...plan, every: every as BackupPlan['every'] })}
            options={[
              { value: 'off', label: t('databases.plan.off') },
              { value: 'hour', label: t('databases.plan.hour') },
              { value: 'day', label: t('databases.plan.day') },
              { value: 'week', label: t('databases.plan.week') },
              ...(saved.every === 'custom' ? [{ value: 'custom', label: t('databases.plan.custom', { cron: saved.cron }) }] : []),
            ]}
          />
        )}
      </FormField>
      {plan.every === 'week' ? (
        <FormField label={t('databases.plan.weekday')}>
          {(field) => (
            <FormSelect
              id={field.id}
              className="w-full"
              value={plan.day}
              onValueChange={(day) => setPlan({ ...plan, day })}
              options={['1', '2', '3', '4', '5', '6', '0'].map((day) => ({ value: day, label: weekday(day, locale) }))}
            />
          )}
        </FormField>
      ) : null}
      {timed ? (
        <FormField
          label={t('databases.plan.time')}
          error={errors.time}
          help={plan.time ? t('databases.plan.localTime', { time: localTime(plan.time, locale) }) : undefined}
        >
          {(field) => <Input {...field} type="time" className="dark:[color-scheme:dark]" value={plan.time} onChange={(event) => setPlan({ ...plan, time: event.target.value })} />}
        </FormField>
      ) : null}
      {on ? (
        <FormField label={t('databases.plan.keep')} error={errors.keep} help={t('databases.plan.keepHelp')}>
          {(field) => <Input {...field} inputMode="numeric" value={keep} onChange={(event) => setKeep(event.target.value)} />}
        </FormField>
      ) : null}
      {errors.save ? (
        <p role="alert" className="text-sm text-destructive">
          {errors.save}
        </p>
      ) : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={saving} onClick={onClose}>
          {t('ui.cancel')}
        </Button>
        <Button type="submit" disabled={saving}>
          {t('databases.plan.save')}
        </Button>
      </DialogFooter>
    </form>
  )
}
