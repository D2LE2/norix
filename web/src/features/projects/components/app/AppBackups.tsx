import { useCallback, useEffect, useState } from 'react'
import { HardDrive } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Role } from '../../../../gen/v1/auth_pb'
import type { ListWorkloadVolumeBackupsResponse, VolumeOperation, Workload } from '../../../../gen/v1/workload_pb'
import { useLocale, type MessageKey } from '../../../../shared/i18n'
import { changes } from '../../../../shared/lib/changes'
import { ConfirmDestructiveDialog } from '../../../../shared/ui/ConfirmDestructiveDialog'
import { FormField, ToggleRow } from '../../../../shared/ui/Form'
import { LayerCard } from '../../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../../shared/ui/States'
import { StatusBadge } from '../../../../shared/ui/StatusBadge'
import { sessionStore } from '../../../auth/services/session'
import { BackupPlanForm } from '../../../databases/components/BackupPlanForm'
import { parseSchedule } from '../../../databases/lib/backup-schedule'
import { sizeLabel } from '../../../databases/lib/database-display'
import { planSentence } from '../../../databases/lib/plan-sentence'
import { BackupsHere, useDestination } from '../../../ops/components/BackupsHere'
import { backupWorkloadVolume, listVolumeBackups, restoreVolumeBackup, setVolumeBackups } from '../../services/projects-api'

const REFRESH_MS = 4000
const STATES: Record<string, MessageKey> = {
  waiting: 'backups.state.waiting',
  pending: 'databases.op.pending',
  running: 'databases.op.running',
  done: 'databases.op.done',
  failed: 'databases.op.failed',
  deleting: 'databases.op.deleting',
}

/** The backups of the volumes of an app: when, which ones, and how to go back to one (#484). */
export function AppBackups({ app, base }: { app: Workload; base: string }) {
  const { t, locale, apiError } = useLocale()
  const navigate = useNavigate()
  const destination = useDestination()
  const [found, setFound] = useState<ListWorkloadVolumeBackupsResponse | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [planning, setPlanning] = useState(false)
  const [chosen, setChosen] = useState<string[]>([])
  const [restoring, setRestoring] = useState<VolumeOperation | null>(null)
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  const refresh = useCallback(async () => {
    try {
      setFound(await listVolumeBackups(app.id))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [app.id, apiError])
  useEffect(() => {
    const look = () => {
      if (!document.hidden) void refresh()
    }
    const first = window.setTimeout(look)
    const timer = window.setInterval(look, REFRESH_MS)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
    }
  }, [refresh])

  const volumes = app.volumeMounts
  if (!volumes.length && found && !found.operations.length) {
    return <ResourceEmpty framed icon={<HardDrive />} title={t('backups.noVolumes')} description={t('backups.noVolumesHint')} actionLabel={t('backups.seeVolumes')} onAction={() => navigate(`${base}/volumes`)} />
  }
  if (!found) return error ? <ErrorState what={t('databases.backupsTitle')} message={error} onRetry={() => void refresh()} /> : <LoadingRows rows={3} />

  const { operations, plans } = found
  const planOf = (name: string) => plans.find((plan) => plan.volumeName === name && plan.schedule)
  const first = volumes.map(({ name }) => planOf(name)).find(Boolean)
  const safety = new Set(operations.map((op) => op.safetyId).filter(Boolean))
  const when = (text: string) => new Date(text).toLocaleString(locale)
  const many = new Set([...volumes.map(({ name }) => name), ...operations.map((op) => op.volumeName)]).size > 1

  async function backUp() {
    setBusy(true)
    try {
      for (const { name } of volumes) await backupWorkloadVolume(app.id, name)
      toast.success(t('backups.started'))
    } catch (cause) {
      toast.error(apiError(cause))
    }
    changes.emit()
    await refresh()
    setBusy(false)
  }

  async function savePlan(schedule: string, keep: number) {
    if (schedule && !chosen.length) throw new Error(t('backups.chooseVolume'))
    for (const { name } of volumes) {
      const on = !!schedule && (volumes.length === 1 || chosen.includes(name))
      await setVolumeBackups(app.id, name, on ? schedule : '', on ? keep : 0)
    }
  }

  function kind(op: VolumeOperation): MessageKey {
    if (op.kind === 'restore') return 'databases.op.restore'
    if (safety.has(op.id)) return 'backups.kind.before'
    return op.scheduled ? 'databases.op.automatic' : 'databases.op.manual'
  }

  return (
    <>
      {error ? <ErrorState what={t('databases.backupsTitle')} message={error} onRetry={() => void refresh()} /> : null}
      <BackupsHere destination={destination} canChange={canChange} />
      {volumes.length ? (
        <LayerCard title={t('databases.plan.heading')} description={t('backups.volumesHint')}>
          <ul className="flex flex-col divide-y divide-[var(--nx-divider)] text-sm">
            {volumes.map(({ name, mountPath }) => {
              const plan = planOf(name)
              return (
                <li key={name} className="py-3 first:pt-0">
                  <p className="[overflow-wrap:anywhere]"><strong className="font-[650]">{name}</strong> <span className="nx-mono text-fg-dim">{mountPath}</span></p>
                  <p className="text-fg-dim">
                    {planSentence(parseSchedule(plan?.schedule ?? ''), t, locale, 'backups.volumeOff')}
                    {plan ? ` ${t('databases.plan.keeps', { count: String(plan.keep) })}` : null}
                    {plan?.nextAt ? ` ${t('databases.plan.next', { date: when(plan.nextAt) })}` : null}
                  </p>
                </li>
              )
            })}
          </ul>
          {canChange ? (
            <div className="mt-2 flex flex-wrap gap-2">
              <Button type="button" disabled={busy || !app.assignedNodeId} onClick={() => void backUp()}>{t('databases.backupNow')}</Button>
              <Button type="button" variant="outline" disabled={busy} onClick={() => {
                setChosen(volumes.filter(({ name }) => !first || planOf(name)).map(({ name }) => name))
                setPlanning(true)
              }}>{t(first ? 'databases.plan.change' : 'databases.plan.set')}</Button>
            </div>
          ) : null}
        </LayerCard>
      ) : null}
      <LayerCard flush title={t('databases.backupsTitle')}>
        {operations.length === 0 ? (
          <p className="px-5 py-6 text-sm text-fg-dim">{t('databases.backupsEmpty')}</p>
        ) : (
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('databases.op.when')}</th>
                {many ? <th scope="col">{t('databases.volume')}</th> : null}
                <th scope="col">{t('databases.op.kind')}</th>
                <th scope="col">{t('databases.op.result')}</th>
                <th scope="col">{t('backups.place')}</th>
                <th scope="col">{t('databases.op.size')}</th>
                <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {operations.map((op) => {
                const good = op.kind === 'backup' && op.status === 'done'
                return (
                  <tr key={op.id}>
                    <td className="nx-cell-primary">{when(op.createdAt)}</td>
                    {many ? <td data-label={t('databases.volume')} className="[overflow-wrap:anywhere]">{op.volumeName}</td> : null}
                    <td data-label={t('databases.op.kind')}>{t(kind(op))}</td>
                    <td data-label={t('databases.op.result')}>
                      <StatusBadge status={op.status === 'done' ? 'ok' : op.status === 'failed' ? 'failed' : 'pending'} label={STATES[op.status] ? t(STATES[op.status]) : op.status} />
                      {op.error ? <p className="mt-1 text-sm text-err [overflow-wrap:anywhere]">{apiError(op.error)}</p> : null}
                    </td>
                    <td data-label={t('backups.place')}>{good ? t(op.remote ? 'backups.place.outside' : 'backups.place.node') : '—'}</td>
                    <td data-label={t('databases.op.size')}>{good ? sizeLabel(op.sizeBytes) : '—'}</td>
                    <td className="nx-cell-actions">
                      {canChange && good ? <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => setRestoring(op)}>{t('databases.restore')}</Button> : null}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        )}
      </LayerCard>

      <Dialog open={planning} onOpenChange={setPlanning}>
        <DialogContent>
          {planning ? (
            <BackupPlanForm
              name={app.name}
              schedule={first?.schedule ?? ''}
              keep={first?.keep ?? 0}
              save={savePlan}
              onClose={() => setPlanning(false)}
              onSaved={async () => {
                setPlanning(false)
                await refresh()
              }}
            >
              {volumes.length > 1 ? (
                <fieldset className="flex flex-col gap-1">
                  <legend className="mb-1.5 text-sm font-medium text-fg-dim">{t('backups.which')}</legend>
                  {volumes.map(({ name }) => (
                    <ToggleRow key={name} label={name} checked={chosen.includes(name)} onChange={(on) => setChosen(on ? [...chosen, name] : chosen.filter((item) => item !== name))} />
                  ))}
                </fieldset>
              ) : null}
            </BackupPlanForm>
          ) : null}
        </DialogContent>
      </Dialog>
      {restoring ? <RestoreDialog key={restoring.id} app={app} backup={restoring} date={when(restoring.createdAt)} onClose={() => setRestoring(null)} onDone={refresh} /> : null}
    </>
  )
}

function RestoreDialog({ app, backup, date, onClose, onDone }: { app: Workload; backup: VolumeOperation; date: string; onClose: () => void; onDone: () => Promise<void> }) {
  const { t } = useLocale()
  const here = app.volumeMounts.some(({ name }) => name === backup.volumeName)
  const [isNew, setNew] = useState(!here)
  const [name, setName] = useState(`${backup.volumeName.slice(0, 50)}-${backup.createdAt.slice(0, 10)}`)
  return (
    <ConfirmDestructiveDialog
      open
      onOpenChange={onClose}
      title={t('databases.restoreTitle')}
      description={t('backups.restoreHint', { name: backup.volumeName, date })}
      actionLabel={t('databases.restore')}
      onConfirm={() => restoreVolumeBackup(app.id, backup.id, isNew ? name.trim() : backup.volumeName, isNew)}
      success={t('databases.restoreStarted')}
      onDone={() => {
        changes.emit()
        return onDone()
      }}
    >
      <fieldset className="flex flex-col gap-2">
        <legend className="sr-only">{t('backups.restoreWhere')}</legend>
        {[
          { value: false, label: t('backups.inPlace'), help: t('backups.inPlaceHelp') },
          { value: true, label: t('backups.newVolume'), help: t('backups.newVolumeHelp') },
        ].filter(({ value }) => value || here).map(({ value, label, help }) => (
          <label key={label} className="flex cursor-pointer items-start gap-3 rounded-lg border border-[var(--nx-control-border)] p-3 hover:bg-hover has-checked:border-[var(--nx-brand)] has-focus-visible:outline-2 has-focus-visible:outline-[var(--nx-brand)]">
            <input type="radio" name="where" checked={isNew === value} onChange={() => setNew(value)} className="mt-0.5 size-4 shrink-0 accent-[var(--nx-brand)]" />
            <span className="text-sm">
              <span className="font-medium text-fg">{label}</span>
              <span className="block text-xs text-fg-dim">{help}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {isNew ? (
        <FormField label={t('backups.newName')}>
          {(field) => <Input {...field} spellCheck={false} autoComplete="off" maxLength={63} value={name} onChange={(event) => setName(event.target.value)} />}
        </FormField>
      ) : null}
      {backup.sha256 ? (
        <div className="text-xs text-fg-dim">
          {t('backups.checksum')} <code className="nx-mono [overflow-wrap:anywhere]">{backup.sha256}</code>
        </div>
      ) : null}
    </ConfirmDestructiveDialog>
  )
}
