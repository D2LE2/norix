import { useCallback, useEffect, useState } from 'react'
import { DatabaseBackup, Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { sessionStore } from '../../auth/services/session'
import { sizeLabel } from '../../databases/lib/database-display'
import { createBackup, downloadBackup, listBackups, restoreBackup, type BackupItem, type Destination } from '../services/ops-api'
import { DestinationCard } from './DestinationCard'

const REFRESH_MS = 4000
/** How the control plane starts the reason of a copy that did not go outside (keepOutside). */
const ONLY_HERE = 'it is only on this server: '

/** Backups of the panel itself. Each database and volume has its own ones on its page. */
export function OpsPage() {
  const { t, locale, apiError } = useLocale()
  const [backups, setBackups] = useState<BackupItem[] | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState('')
  const [toRestore, setToRestore] = useState<BackupItem | null>(null)
  const [destination, setDestination] = useState<Destination | null>(null)
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  const refresh = useCallback(async () => {
    try {
      setBackups(await listBackups())
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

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

  async function run(name: string, action: () => Promise<unknown>, success: string) {
    setBusy(name)
    try {
      await action()
      toast.success(success)
    } catch (cause) {
      toast.error(apiError(cause))
    }
    setBusy('')
    await refresh()
  }

  const when = (item: BackupItem) => new Date(item.CreatedAt).toLocaleString(locale)
  const create = () => void run('create', createBackup, t('ops.created'))
  const creating = busy === 'create'

  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="max-w-2xl">
          <h1 className="nx-title">{t('ops.title')}</h1>
          <p className="text-sm text-fg-dim">{t('ops.subtitle')}</p>
        </div>
        {canChange && backups?.length ? (
          <Button type="button" size="lg" disabled={!!busy} onClick={create}>
            {creating ? <Loader2Icon data-icon="inline-start" className="animate-spin" aria-hidden /> : <DatabaseBackup data-icon="inline-start" aria-hidden />}
            {t(creating ? 'ops.creatingBackup' : 'ops.createBackup')}
          </Button>
        ) : null}
      </header>
      {error ? <ErrorState what={t('ops.title')} message={error} onRetry={() => void refresh()} /> : null}
      {!backups ? (
        error ? null : <LoadingRows rows={3} columns={4} />
      ) : backups.length ? (
        <LayerCard flush title={t('ops.saved')} description={t(destination?.source ? 'ops.alsoOutside' : 'ops.onlyHere')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('ui.created')}</th>
                <th scope="col">{t('ui.state')}</th>
                <th scope="col">{t('ui.size')}</th>
                <th scope="col">{t('backups.place')}</th>
                <th scope="col">{t('ops.by')}</th>
                <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {backups.map((item) => {
                const failed = item.Status === 'failed'
                const usable = item.Status === 'completed' || item.Status === 'restored'
                return (
                  <tr key={item.ID}>
                    <td className="nx-cell-primary">{when(item)}</td>
                    <td data-label={t('ui.state')}>
                      <StatusBadge
                        status={usable ? 'ok' : failed ? 'failed' : 'pending'}
                        label={t(item.Status === 'restored' ? 'ops.state.restored' : usable ? 'ops.state.good' : failed ? 'databases.op.failed' : 'databases.op.running')}
                      />
                      {failed && item.Message ? <p className="mt-1 text-sm text-err [overflow-wrap:anywhere]">{apiError(item.Message)}</p> : null}
                    </td>
                    <td data-label={t('ui.size')}>{usable ? sizeLabel(item.SizeBytes) : '—'}</td>
                    <td data-label={t('backups.place')}>
                      {usable ? t(item.Remote ? 'backups.place.panelOutside' : 'backups.place.panel') : '—'}
                      {usable && !item.Remote && item.Message.startsWith(ONLY_HERE) ? <p className="mt-1 text-sm text-err [overflow-wrap:anywhere]">{apiError(item.Message.slice(ONLY_HERE.length))}</p> : null}
                    </td>
                    <td data-label={t('ops.by')} className="[overflow-wrap:anywhere]">{item.CreatedBy || '—'}</td>
                    <td className="nx-cell-actions">
                      {canChange && usable ? (
                        <div className="flex justify-end gap-2">
                          <Button type="button" size="sm" variant="ghost" disabled={!!busy} onClick={() => void run(item.ID, () => downloadBackup(item), t('ops.downloading', { file: item.Filename }))}>
                            {t('ops.download')}
                          </Button>
                          <Button type="button" size="sm" variant="outline" disabled={!!busy} onClick={() => setToRestore(item)}>
                            {t('ops.restore')}
                          </Button>
                        </div>
                      ) : null}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </LayerCard>
      ) : (
        <ResourceEmpty
          framed
          icon={<DatabaseBackup />}
          title={t('ops.none')}
          description={t('ops.noneDesc')}
          actionLabel={canChange ? t(creating ? 'ops.creatingBackup' : 'ops.createBackup') : undefined}
          onAction={canChange && !busy ? create : undefined}
        />
      )}

      <DestinationCard canChange={canChange} onChanged={setDestination} />

      <ConfirmDestructiveDialog
        open={toRestore !== null}
        onOpenChange={(open) => !open && setToRestore(null)}
        title={t('ops.restoreTitle')}
        description={t('ops.restoreDesc', { date: toRestore ? when(toRestore) : '' })}
        consequences={[t('ops.restoreLose'), t('ops.restoreKeep'), t('ops.restoreSignIn')]}
        confirmText={t('ops.restoreWord')}
        actionLabel={t('ops.restore')}
        busyLabel={t('ops.restoring')}
        onConfirm={() => restoreBackup(toRestore?.ID ?? '')}
        success={t('ops.restored')}
        onDone={refresh}
      />
    </section>
  )
}
