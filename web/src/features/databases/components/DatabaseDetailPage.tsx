import { useCallback, useEffect, useState } from 'react'
import { Copy, DatabaseBackup, Eye, EyeOff, LayoutDashboard, Loader2Icon, Settings2 } from 'lucide-react'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import type { ManagedDatabase, ManagedDatabaseOperation } from '../../../gen/v1/database_pb'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { changes } from '../../../shared/lib/changes'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { sessionStore } from '../../auth/services/session'
import type { ResourceChrome } from '../../dashboard/resource-chrome'
import { listNodes } from '../../nodes/services/nodes-api'
import { databasePhase, databaseState, dbStatus, engineLabel, timeLabel, type DatabasePhase } from '../lib/database-display'
import { deleteManagedDatabase, getManagedDatabase, revealManagedDatabaseUri } from '../services/databases-api'
import { ConnectApp } from './ConnectApp'
import { DatabaseBackups } from './DatabaseBackups'

const PHASES: Partial<Record<DatabasePhase, MessageKey>> = {
  queued: 'databases.phase.queued',
  assigning: 'databases.phase.assigning',
  starting: 'databases.phase.starting',
  deleting: 'databases.phase.deleting',
  backing_up: 'databases.phase.backingUp',
  restoring: 'databases.phase.restoring',
}
const REFRESH_MS = 3000

/** A database: how to use it, its backups and its settings (#303). */
export function DatabaseDetailPage() {
  const { databaseId = '', section = '' } = useParams()
  if (section && !['backups', 'settings'].includes(section)) return <Navigate to={`/databases/${databaseId}`} replace />
  return <DatabaseView key={databaseId} databaseId={databaseId} section={section} />
}

function DatabaseView({ databaseId, section }: { databaseId: string; section: string }) {
  const { t, locale, apiError } = useLocale()
  const navigate = useNavigate()
  const [found, setFound] = useState<{ database: ManagedDatabase; operations: ManagedDatabaseOperation[] } | null>(null)
  const [nodes, setNodes] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [uri, setUri] = useState('')
  const [shown, setShown] = useState(false)
  const [busy, setBusy] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [connecting, setConnecting] = useState(false)
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  const refresh = useCallback(async () => {
    try {
      setFound(await getManagedDatabase(databaseId))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [databaseId, apiError])

  useEffect(() => {
    listNodes().then(
      (all) => setNodes(Object.fromEntries(all.map((node) => [node.id, node.name]))),
      () => undefined, // the page works without the name
    )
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

  const failure = error ? <ErrorState what={t('data.database.kind')} message={error} onRetry={() => void refresh()} /> : null
  if (!found) {
    return (
      <ResourceWorkspace chrome={null}>
        <h1 className="sr-only">{t('data.database.kind')}</h1>
        {failure ?? <LoadingRows rows={3} />}
        {failure ? <Button asChild variant="outline" className="self-start"><Link to="/databases">{t('common.back')}</Link></Button> : null}
      </ResourceWorkspace>
    )
  }

  const { database, operations } = found
  const base = `/databases/${database.id}`
  const status = dbStatus(database)
  const state = databaseState(database)
  const phase = PHASES[databasePhase(database)]
  const nodeName = nodes[database.nodeId] ?? ''
  const usable = !!database.connectionUri && ['ready', 'running', 'active', 'backing_up'].includes(status)
  const lastError = (database.lastError || '').trim()
  const lastBackup = operations.find((op) => op.kind === 'backup' && (op.status === 'done' || op.status === 'failed'))
  const goodBackup = operations.find((op) => op.kind === 'backup' && op.status === 'done')

  async function run(action: () => Promise<unknown>) {
    setBusy(true)
    try {
      await action()
    } catch (cause) {
      toast.error(apiError(cause))
    } finally {
      setBusy(false)
    }
  }
  /** The address with its password. Each reading is written in the audit log, so it is read once. */
  async function complete() {
    const value = uri || (await revealManagedDatabaseUri(databaseId))
    setUri(value)
    return value
  }
  const copy = () => run(async () => {
    const value = await complete()
    try {
      await navigator.clipboard.writeText(value)
      toast.success(t('common.copied'))
    } catch {
      setShown(true)
      toast.error(t('nodes.new.copyFailed'))
    }
  })
  const show = () => run(async () => {
    if (!shown) await complete()
    setShown(!shown)
  })

  const chrome: ResourceChrome = {
    id: database.id,
    name: database.name,
    kind: t('data.database.kind'),
    status: state.status,
    statusLabel: state.label ? t(state.label) : undefined,
    crumbs: [{ label: t('nav.databases'), to: '/databases' }, { label: database.name }],
    menu: {
      groups: [
        {
          items: [
            { to: base, label: t('infra.node.menu.overview'), icon: LayoutDashboard, end: true },
            { to: `${base}/backups`, label: t('databases.backupsTitle'), icon: DatabaseBackup },
            { to: `${base}/settings`, label: t('ui.settings'), icon: Settings2 },
          ],
        },
      ],
    },
  }

  return (
    <ResourceWorkspace chrome={chrome} summary={nodeName ? t('databases.where', { engine: engineLabel(database.engine), node: nodeName }) : engineLabel(database.engine)}>
      {failure}
      {phase ? (
        <p role="status" className="flex items-center gap-2 rounded-2xl bg-hover px-(--nx-pad) py-4 text-sm">
          <Loader2Icon className="size-4 shrink-0 animate-spin" aria-hidden />
          {t(phase)}
        </p>
      ) : null}
      {lastError && status !== 'deleting' ? (
        <section role="alert" className="rounded-2xl bg-err-wash px-(--nx-pad) py-4 text-sm">
          <h2 className="mb-1 font-[650]">{t('databases.failed')}</h2>
          <p className="text-fg-dim [overflow-wrap:anywhere]">{lastError}</p>
        </section>
      ) : null}

      {section === 'backups' ? (
        <DatabaseBackups database={database} operations={operations} nodeName={nodeName || database.nodeId.slice(0, 8)} canMutate={canChange} busy={busy} run={run} refresh={refresh} />
      ) : section === 'settings' ? (
        <>
          <LayerCard title={t('nodes.facts')}>
            <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-2">
              {[
                [t('databases.engine'), engineLabel(database.engine)],
                [t('databases.node'), nodeName || '—'],
                [t('databases.port'), database.hostPort ? `127.0.0.1:${database.hostPort}` : '—'],
                [t('databases.volume'), database.volumePath || '—'],
                [t('databases.container'), database.containerId.slice(0, 12) || '—'],
                ['ID', database.id],
              ].map(([name, value]) => (
                <div key={name} className="min-w-0">
                  <dt className="text-fg-dim">{name}</dt>
                  <dd className="[overflow-wrap:anywhere]">{value}</dd>
                </div>
              ))}
            </dl>
          </LayerCard>
          <LayerCard title={t('databases.delete')} description={t('databases.deleteHint')}>
            <Button type="button" variant="destructive" disabled={!canChange || status === 'deleting'} onClick={() => setRemoving(true)}>{t('databases.delete')}</Button>
          </LayerCard>
        </>
      ) : (
        <>
          <LayerCard title={t('databases.address')} description={t('databases.addressHint')}>
            {usable ? (
              <>
                <pre className="nx-mono rounded-lg bg-hover p-4 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]" data-testid="database-address">{shown && uri ? uri : database.connectionUri}</pre>
                {canChange ? (
                  <div className="mt-4 flex flex-wrap gap-2">
                    <Button type="button" onClick={() => setConnecting(true)}>{t('databases.connect')}</Button>
                    <Button type="button" variant="outline" disabled={busy} onClick={() => void copy()}><Copy data-icon="inline-start" aria-hidden />{t('databases.copyUri')}</Button>
                    <Button type="button" variant="ghost" disabled={busy} onClick={() => void show()}>
                      {shown ? <EyeOff data-icon="inline-start" aria-hidden /> : <Eye data-icon="inline-start" aria-hidden />}
                      {t(shown ? 'databases.hideUri' : 'databases.revealUri')}
                    </Button>
                  </div>
                ) : null}
              </>
            ) : (
              <p className="text-sm text-fg-dim">{t('databases.addressLater')}</p>
            )}
          </LayerCard>
          <LayerCard title={t('databases.backupsTitle')}>
            <p className={`text-sm ${lastBackup?.status === 'failed' ? 'text-err' : 'text-fg-dim'}`}>
              {t(lastBackup?.status === 'failed' ? 'databases.backupFailed' : database.backupSchedule ? 'databases.backupsOn' : 'databases.plan.offText')}{' '}
              {goodBackup ? t('databases.goodBackup', { date: timeLabel(goodBackup.createdAt, locale) }) : t('databases.plan.noGood')}
            </p>
            <Button asChild variant="outline" className="mt-4"><Link to={`${base}/backups`}>{t('databases.seeBackups')}</Link></Button>
          </LayerCard>
        </>
      )}

      <ConnectApp database={database} nodeName={nodeName} open={connecting} onOpenChange={setConnecting} />
      <ConfirmDestructiveDialog
        open={removing}
        onOpenChange={setRemoving}
        title={t('databases.deleteTitle')}
        description={t('databases.deleteBody', { name: database.name })}
        confirmText={database.name}
        actionLabel={t('databases.delete')}
        onConfirm={() => deleteManagedDatabase(database.id)}
        success={t('destroy.database', { name: database.name })}
        onDone={() => {
          changes.emit()
          navigate('/databases')
        }}
      />
    </ResourceWorkspace>
  )
}
