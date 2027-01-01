import { useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { useLocale } from '../../../../shared/i18n'
import { relativeAge } from '../../../../shared/lib/format'
import { ConfirmDestructiveDialog } from '../../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../../shared/ui/LayerCard'
import { StatusBadge } from '../../../../shared/ui/StatusBadge'
import { backupWorkloadVolume, deleteWorkloadVolume } from '../../services/projects-api'
import { VolumeMountsEditor, volumeMountsToRows, volumeRowsToMounts } from '../VolumeMountsEditor'
import { SaveButtons, wantsDeploy, type AppSectionProps } from './parts'

type Backup = { id: string; name: string; status: string; error?: string; created_at: string }

function read<T>(text: string, otherwise: T): T {
  try {
    return (JSON.parse(text || 'null') as T | null) ?? otherwise
  } catch {
    return otherwise
  }
}

export function AppVolumes({ app, base, busy, canDeploy, error, save, onChanged }: AppSectionProps & { onChanged: () => void }) {
  const { t, apiError } = useLocale()
  const [rows, setRows] = useState(() => volumeMountsToRows(app.volumeMounts))
  const [wrong, setWrong] = useState('')
  const [asking, setAsking] = useState(false)
  const [gone, setGone] = useState<string | null>(null)
  const pending = read<{ op?: string; name?: string }>(app.volumePendingOpJson, {})
  const backups = read<Backup[]>(app.volumeBackupsJson, [])
  const last = (name: string, good = false) => backups.filter((item) => item.name === name && (!good || item.status === 'done')).sort((a, b) => b.created_at.localeCompare(a.created_at))[0]
  const blocked = asking || !!pending.op || !app.assignedNodeId

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setWrong('')
    try {
      const volumeMounts = volumeRowsToMounts(rows, t('volumes.incomplete'))
      if (app.idle?.seconds && volumeMounts.length) {
        setWrong(t('idle.noVolume'))
        return
      }
      void save({ volumeMounts }, wantsDeploy(event.nativeEvent))
    } catch (cause) {
      setWrong(apiError(cause))
    }
  }

  async function backup(name: string) {
    setAsking(true)
    try {
      await backupWorkloadVolume(app.id, name)
      toast.success(t('app.volumes.backingUp', { name }))
      onChanged()
    } catch (cause) {
      toast.error(apiError(cause))
    } finally {
      setAsking(false)
    }
  }

  return (
    <>
      <LayerCard title={t('appDetail.field.volumes')} description={t('app.volumes.hint')}>
        <form onSubmit={onSubmit}>
          <VolumeMountsEditor idPrefix="edit-vol" rows={rows} onChange={setRows} disabled={busy} />
          <SaveButtons busy={busy} canDeploy={canDeploy} error={wrong || error} />
        </form>
      </LayerCard>
      {app.volumeMounts.length ? (
        <LayerCard flush title={t('app.volumes.data')} description={t('appDetail.volumesStay')} actions={<Button asChild variant="outline" size="sm"><Link to={`${base}/backups`}>{t('databases.seeBackups')}</Link></Button>}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('volumes.name')}</th>
                <th scope="col">{t('app.volumes.lastBackup')}</th>
                <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {app.volumeMounts.map((mount) => {
                const saved = last(mount.name)
                const good = last(mount.name, true)
                return (
                  <tr key={mount.name}>
                    <td className="nx-cell-primary [overflow-wrap:anywhere]">{mount.name}</td>
                    <td data-label={t('app.volumes.lastBackup')}>
                      {pending.op && pending.name === mount.name ? (
                        <StatusBadge status="deploying" label={t(pending.op === 'delete' ? 'appDetail.summary.volumeDeleting' : 'appDetail.summary.volumeBackingUp')} />
                      ) : saved ? (
                        <span className="min-w-0">
                          <StatusBadge status={saved.status === 'done' ? 'ok' : 'failed'} label={saved.status === 'done' ? relativeAge(t, saved.created_at) : undefined} />
                          {saved.error ? <span className="block text-xs text-err [overflow-wrap:anywhere]">{apiError(saved.error)}</span> : null}
                          {saved.status === 'done' ? null : <span className="block text-xs">{good ? t('backups.lastGood', { age: relativeAge(t, good.created_at) }) : t('databases.plan.noGood')}</span>}
                        </span>
                      ) : (
                        t('time.never')
                      )}
                    </td>
                    <td className="nx-cell-actions">
                      <span className="flex justify-end gap-2">
                        <Button type="button" variant="outline" size="sm" disabled={blocked} onClick={() => void backup(mount.name)}>{t('appDetail.summary.volumeBackup')}</Button>
                        <Button type="button" variant="outline" size="sm" disabled={blocked} onClick={() => setGone(mount.name)}>{t('app.volumes.delete')}</Button>
                      </span>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </LayerCard>
      ) : null}
      <ConfirmDestructiveDialog
        open={gone !== null}
        onOpenChange={(open) => { if (!open) setGone(null) }}
        title={t('destroy.volumeTitle')}
        description={t('destroy.volumeBody', { name: gone ?? '' })}
        confirmText={gone ?? undefined}
        actionLabel={t('common.delete')}
        onConfirm={async () => { if (gone) await deleteWorkloadVolume(app.id, gone) }}
        success={t('destroy.volume')}
        onDone={onChanged}
      />
    </>
  )
}
