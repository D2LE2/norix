import { useEffect, useState } from 'react'
import { Loader2Icon, Settings2 } from 'lucide-react'
import { useNavigate, useParams } from 'react-router-dom'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import type { ManagedDatabase } from '../../../gen/v1/database_pb'
import { deleteManagedDatabase, getManagedDatabase } from '../services/databases-api'
import {
  databasePhase,
  dbStatus,
  engineLabel,
  isDatabaseInProgress,
  type DatabasePhase,
} from '../lib/database-display'
import { useLocale, type MessageKey } from '../../../shared/i18n'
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

const POLL_MS = 3000

export function DatabaseDetailPage() {
  const { t } = useLocale()
  const { databaseId = '' } = useParams()
  const navigate = useNavigate()
  const [database, setDatabase] = useState<ManagedDatabase | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [actionBusy, setActionBusy] = useState(false)
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)

  async function refresh() {
    const item = await getManagedDatabase(databaseId)
    setDatabase(item)
    return item
  }

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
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
      void getManagedDatabase(databaseId)
        .then(setDatabase)
        .catch((cause) => {
          // Row purged after delete — leave detail.
          const msg = cause instanceof Error ? cause.message : ''
          if (msg.toLowerCase().includes('not found') || msg.includes('404') || msg.includes('CodeNotFound')) {
            navigate('/databases')
          }
        })
    }, POLL_MS)
    return () => window.clearInterval(timer)
  }, [databaseId, database?.status, navigate])

  async function onDelete() {
    if (!database) return
    setActionBusy(true)
    setError('')
    try {
      const result = await deleteManagedDatabase(database.id)
      setDeleteConfirmOpen(false)
      if (!result || result.status === 'deleting') {
        // Soft-delete in progress: keep polling, or navigate if already purged.
        try {
          await refresh()
        } catch {
          navigate('/databases')
        }
      } else {
        setDatabase(result)
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not delete database')
    } finally {
      setActionBusy(false)
    }
  }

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
        disabled={actionBusy || status === 'deleting'}
        onClick={() => setDeleteConfirmOpen(true)}
      >
        {actionBusy ? <Loader2Icon className="size-4 animate-spin" /> : null}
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
              ? database.connectionUri
              : t('databases.connectionUriPending')}
          </code>
          <p className="text-muted-foreground">
            volume {database.volumePath || '—'} · container {database.containerId || '—'}
            {database.nodeId ? ` · node ${database.nodeId.slice(0, 8)}` : ''}
          </p>
        </CardContent>
      </Card>

      <div className="grid gap-3 sm:grid-cols-2">
        <Card size="sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">{t('databases.backupsTitle')}</CardTitle>
            <CardDescription>{t('databases.backupsHint')}</CardDescription>
          </CardHeader>
          <CardContent>
            <p className="text-sm text-muted-foreground">{t('databases.backupsBody')}</p>
          </CardContent>
        </Card>
        <Card size="sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">{t('databases.volumesTitle')}</CardTitle>
            <CardDescription>{t('databases.volumesHint')}</CardDescription>
          </CardHeader>
          <CardContent>
            <p className="text-sm text-muted-foreground">{t('databases.volumesBody')}</p>
          </CardContent>
        </Card>
      </div>

      <AlertDialog open={deleteConfirmOpen} onOpenChange={setDeleteConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('databases.deleteTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('databases.deleteBody', { name: database.name })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={actionBusy}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={actionBusy}
              onClick={(event) => {
                event.preventDefault()
                void onDelete()
              }}
            >
              {t('databases.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </ResourceWorkspace>
  )
}
