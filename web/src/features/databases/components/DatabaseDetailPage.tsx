import { useEffect, useState } from 'react'
import { Eye, Loader2Icon, Settings2 } from 'lucide-react'
import { useNavigate, useParams } from 'react-router-dom'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import type { ManagedDatabase, ManagedDatabaseOperation } from '../../../gen/v1/database_pb'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { sessionStore } from '../../auth/services/session'
import { listNodes } from '../../nodes/services/nodes-api'
import {
  backupManagedDatabase,
  deleteManagedDatabase,
  getManagedDatabase,
  restoreManagedDatabase,
  revealManagedDatabaseUri,
} from '../services/databases-api'
import {
  databasePhase,
  dbStatus,
  engineLabel,
  isDatabaseInProgress,
  sizeLabel,
  timeLabel,
  type DatabasePhase,
} from '../lib/database-display'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { CopyButton } from '../../../shared/ui/CopyButton'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import type { ResourceChrome } from '../../dashboard/resource-chrome'

const PHASE_COPY: Record<DatabasePhase, MessageKey> = {
  queued: 'databases.phase.queued',
  assigning: 'databases.phase.assigning',
  starting: 'databases.phase.starting',
  ready: 'databases.phase.ready',
  failed: 'databases.phase.failed',
  deleting: 'databases.phase.deleting',
  backing_up: 'databases.phase.backingUp',
  restoring: 'databases.phase.restoring',
}

const OPERATION_STATUS: Record<string, MessageKey> = {
  pending: 'databases.op.pending',
  running: 'databases.op.running',
  done: 'databases.op.done',
  failed: 'databases.op.failed',
}

const POLL_MS = 3000

function canMutate() {
  const role = sessionStore.getUser()?.role
  return role === 1 || role === 2
}

export function DatabaseDetailPage() {
  const { t, locale, apiError } = useLocale()
  const { databaseId = '' } = useParams()
  const navigate = useNavigate()
  const [nodeNames, setNodeNames] = useState<Record<string, string>>({})
  useEffect(() => {
    void listNodes()
      .then((nodes) => setNodeNames(Object.fromEntries(nodes.map((node) => [node.id, node.name]))))
      .catch(() => { /* the id stays */ })
  }, [])
  const [database, setDatabase] = useState<ManagedDatabase | null>(null)
  const [operations, setOperations] = useState<ManagedDatabaseOperation[]>([])
  const [revealedUri, setRevealedUri] = useState('')
  const [busy, setBusy] = useState(false)
  const [restoreFrom, setRestoreFrom] = useState<ManagedDatabaseOperation | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)

  async function refresh() {
    const result = await getManagedDatabase(databaseId)
    setDatabase(result.database)
    setOperations(result.operations)
  }

  async function run(action: () => Promise<unknown>) {
    setBusy(true)
    setError('')
    try {
      await action()
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
      setRevealedUri('')
      setLoading(true)
      try {
        await refresh()
      } catch (cause) {
        if (!cancelled) {
          setDatabase(null)
          setError(cause instanceof Error ? cause.message : 'Could not load database')
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    return () => {
      cancelled = true
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reload when id changes
  }, [databaseId])

  useEffect(() => {
    if (!database || !isDatabaseInProgress(dbStatus(database))) return
    const timer = window.setInterval(() => {
      void refresh()
        .catch((cause) => {
          // Row purged after delete — leave detail.
          const msg = cause instanceof Error ? cause.message : ''
          if (msg.toLowerCase().includes('not found') || msg.includes('404') || msg.includes('CodeNotFound')) {
            navigate('/databases')
          }
        })
    }, POLL_MS)
    return () => window.clearInterval(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- poll while the status is in progress
  }, [databaseId, database?.status, navigate])


  if (loading && !database) {
    return (
      <ResourceWorkspace chrome={null}>
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2Icon className="size-4 animate-spin" aria-hidden />
          <span>{t('common.loading')}</span>
        </div>
      </ResourceWorkspace>
    )
  }

  if (!database) {
    return (
      <ResourceWorkspace chrome={null}>
        <div className="flex flex-col gap-4">
          <p className="text-sm text-muted-foreground">{error || t('databases.notFound')}</p>
          <Button type="button" variant="outline" onClick={() => navigate('/databases')}>
            {t('common.back')}
          </Button>
        </div>
      </ResourceWorkspace>
    )
  }

  const status = dbStatus(database)
  const phase = databasePhase(database)
  const inProgress = isDatabaseInProgress(status)
  const lastError = (database.lastError || '').trim()
  const showUri = status === 'ready' || status === 'running' || status === 'active'

  const chrome: ResourceChrome = {
    id: database.id,
    name: database.name,
    kind: t('data.database.kind'),
    status,
    statusLabel: status,
    crumbs: [
      { label: t('data.databases.back'), to: '/databases' },
      { label: database.name },
    ],
    actions: (
      <Button
        type="button"
        size="sm"
        variant="destructive"
        disabled={status === 'deleting'}
        onClick={() => setDeleteConfirmOpen(true)}
      >
        {t('databases.delete')}
      </Button>
    ),
    menu: {
      backLabel: t('data.databases.back'),
      groups: [
        {
          items: [
            { to: `/databases/${database.id}`, label: t('data.database.menu.general'), icon: Settings2, end: true },
          ],
        },
      ],
    },
  }

  return (
    <ResourceWorkspace
      chrome={chrome}
      summary={
        <span>
          {engineLabel(database.engine)}
          {database.hostPort ? ` · port ${database.hostPort}` : ''}
          {inProgress ? (
            <>
              {' · '}
              <span className="inline-flex items-center gap-1.5" role="status">
                <Loader2Icon className="size-3.5 animate-spin" aria-hidden />
                {t('databases.polling')}
              </span>
            </>
          ) : null}
        </span>
      }
    >
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      {inProgress ? (
        <Alert>
          <AlertTitle>{t('databases.phaseTitle')}</AlertTitle>
          <AlertDescription>{t(PHASE_COPY[phase])}</AlertDescription>
        </Alert>
      ) : null}

      {status === 'failed' && lastError ? (
        <Alert variant="destructive">
          <AlertTitle>{t('databases.lastErrorTitle')}</AlertTitle>
          <AlertDescription>{lastError}</AlertDescription>
        </Alert>
      ) : null}

      {inProgress && lastError && status !== 'failed' ? (
        <Alert>
          <AlertTitle>{t('databases.lastErrorWhilePending')}</AlertTitle>
          <AlertDescription>{lastError}</AlertDescription>
        </Alert>
      ) : null}

      <Card>
        <CardContent className="flex flex-col gap-2 pt-6 text-sm">
          <p className="text-xs font-medium text-muted-foreground">{t('databases.connectionUri')}</p>
          <code className="block break-all rounded-lg border bg-muted/40 p-2 font-mono text-xs">
            {showUri && database.connectionUri
              ? revealedUri || database.connectionUri
              : t('databases.connectionUriPending')}
          </code>
          {showUri && database.connectionUri ? (
            <div className="flex flex-wrap items-center gap-2">
              {revealedUri ? (
                <CopyButton value={revealedUri} label={t('databases.copyUri')} />
              ) : canMutate() ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() =>
                    void run(async () => setRevealedUri(await revealManagedDatabaseUri(database.id)))
                  }
                >
                  <Eye data-icon="inline-start" aria-hidden />
                  {t('databases.revealUri')}
                </Button>
              ) : null}
              <p className="text-muted-foreground">{t('databases.connectionUriHint')}</p>
            </div>
          ) : null}
          <p className="text-muted-foreground">
            volume {database.volumePath || '—'} · container {database.containerId || '—'}
            {database.nodeId ? ` · ${nodeNames[database.nodeId] ?? `node ${database.nodeId.slice(0, 8)}`}` : ''}
          </p>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <CardTitle className="text-base">{t('databases.backupsTitle')}</CardTitle>
            <CardDescription>{t('databases.backupsHint')}</CardDescription>
          </div>
          {canMutate() ? (
            <Button
              type="button"
              size="sm"
              disabled={busy || status !== 'ready'}
              onClick={() =>
                void run(async () => {
                  await backupManagedDatabase(database.id)
                  await refresh()
                })
              }
            >
              {t('databases.backupNow')}
            </Button>
          ) : null}
        </CardHeader>
        <CardContent>
          {operations.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('databases.backupsEmpty')}</p>
          ) : (
            <div className="overflow-x-auto rounded-lg border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('databases.op.when')}</TableHead>
                    <TableHead>{t('databases.op.kind')}</TableHead>
                    <TableHead>{t('databases.op.result')}</TableHead>
                    <TableHead>{t('databases.op.size')}</TableHead>
                    <TableHead />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {operations.map((op) => (
                    <TableRow key={op.id}>
                      <TableCell>{timeLabel(op.createdAt, locale)}</TableCell>
                      <TableCell>
                        {t(op.kind === 'restore' ? 'databases.op.restore' : 'databases.op.backup')}
                      </TableCell>
                      <TableCell className="max-w-md whitespace-normal">
                        {OPERATION_STATUS[op.status] ? t(OPERATION_STATUS[op.status]) : op.status}
                        {op.error ? <p className="break-words text-destructive">{op.error}</p> : null}
                      </TableCell>
                      <TableCell>
                        {op.sizeBytes ? sizeLabel(op.sizeBytes) : '—'}
                        {op.remote ? ' (S3)' : ''}
                      </TableCell>
                      <TableCell className="text-right">
                        {canMutate() && op.kind === 'backup' && op.status === 'done' ? (
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            disabled={busy || status !== 'ready'}
                            onClick={() => setRestoreFrom(op)}
                          >
                            {t('databases.restore')}
                          </Button>
                        ) : null}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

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
        open={deleteConfirmOpen}
        onOpenChange={setDeleteConfirmOpen}
        title={t('databases.deleteTitle')}
        description={t('databases.deleteBody', { name: database.name })}
        confirmText={database.name}
        actionLabel={t('databases.delete')}
        onConfirm={() => deleteManagedDatabase(database.id)}
        success={t('destroy.database', { name: database.name })}
        onDone={() => refresh().catch(() => navigate('/databases'))}
      />
    </ResourceWorkspace>
  )
}
