import { useEffect, useMemo, useState } from 'react'
import { DatabaseBackup, Download, Loader2Icon, RefreshCw } from 'lucide-react'
import { cn } from 'cn'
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
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  createBackup,
  downloadBackup,
  listAlerts,
  listBackups,
  restoreBackup,
  type AlertItem,
  type BackupItem,
} from '../services/ops-api'

function formatBytes(value: number) {
  if (!value) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let size = value
  let idx = 0
  while (size >= 1024 && idx < units.length - 1) {
    size /= 1024
    idx += 1
  }
  return `${size.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`
}

function backupStatusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = (status || '').toLowerCase()
  if (key === 'completed' || key === 'restored' || key === 'active') return 'default'
  if (key === 'failed') return 'destructive'
  return 'secondary'
}

function alertSeverityVariant(severity: string): 'default' | 'destructive' | 'secondary' {
  return severity === 'critical' ? 'destructive' : 'secondary'
}

export function OpsPage() {
  const [backups, setBackups] = useState<BackupItem[]>([])
  const [alerts, setAlerts] = useState<AlertItem[]>([])
  const [selectedId, setSelectedId] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState('')
  const [restoreConfirmOpen, setRestoreConfirmOpen] = useState(false)

  async function refresh() {
    try {
      const [backupItems, alertItems] = await Promise.all([listBackups(), listAlerts()])
      setBackups(backupItems)
      setAlerts(alertItems)
      if (selectedId && !backupItems.some((item) => item.ID === selectedId)) setSelectedId('')
      setError('')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not load operations')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void refresh()
    const timer = window.setInterval(() => { void refresh() }, 8000)
    return () => window.clearInterval(timer)
  }, [])

  async function onBackup() {
    setBusy('backup')
    setNotice('')
    setError('')
    try {
      const result = await createBackup()
      setNotice(result.error
        ? `Backup with issues: ${result.error}`
        : `Backup created: ${result.backup.Filename}`)
      await refresh()
      if (result.backup?.ID) setSelectedId(result.backup.ID)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Backup failed')
    } finally {
      setBusy('')
    }
  }

  async function onRestore(backup: BackupItem) {
    setBusy(backup.ID)
    setNotice('')
    setError('')
    try {
      const result = await restoreBackup(backup.ID)
      setNotice(result.error ? `Restore issues: ${result.error}` : `Restored ${backup.Filename}`)
      setRestoreConfirmOpen(false)
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Restore failed')
    } finally {
      setBusy('')
    }
  }

  async function onDownload(backup: BackupItem) {
    setBusy(`dl-${backup.ID}`)
    setError('')
    try {
      await downloadBackup(backup)
      setNotice(`Downloading ${backup.Filename}`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Download failed')
    } finally {
      setBusy('')
    }
  }

  const completed = backups.filter((item) => item.Status === 'completed' || item.Status === 'restored')
  const lastBackup = completed[0]
  const selected = backups.find((item) => item.ID === selectedId) ?? null
  const canDownloadSelected = selected
    ? selected.Status === 'completed' || selected.Status === 'restored'
    : false

  const tableBackups = useMemo(() => backups, [backups])

  const metrics = [
    { label: 'Backups', value: loading ? null : String(completed.length) },
    { label: 'Last size', value: lastBackup ? formatBytes(lastBackup.SizeBytes) : '—' },
    { label: 'Open alerts', value: loading ? null : String(alerts.length) },
    { label: 'Total files', value: loading ? null : String(backups.length) },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">Operations</h1>
          <p className="text-sm text-muted-foreground">PostgreSQL snapshots, alerts, and restore path</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" type="button" onClick={() => void refresh()}>
            <RefreshCw data-icon="inline-start" />
            Refresh
          </Button>
          <Button type="button" size="sm" disabled={busy === 'backup'} onClick={() => void onBackup()}>
            <DatabaseBackup data-icon="inline-start" />
            {busy === 'backup' ? 'Creating…' : 'Create backup'}
          </Button>
        </div>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? <p className="text-sm text-muted-foreground" role="status">{notice}</p> : null}

      {busy === 'backup' ? (
        <Alert>
          <AlertTitle>Creating Postgres backup</AlertTitle>
          <AlertDescription>Running pg_dump in NORIX_BACKUP_DIR.</AlertDescription>
        </Alert>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {metrics.map((item) => (
          <Card key={item.label} size="sm">
            <CardHeader className="pb-2">
              <CardDescription>{item.label}</CardDescription>
              <CardTitle className="text-2xl tabular-nums">
                {item.value === null ? <Skeleton className="h-7 w-10" /> : item.value}
              </CardTitle>
            </CardHeader>
          </Card>
        ))}
      </div>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(280px,380px)]">
        <Card>
          <CardHeader>
            <CardTitle>Backups</CardTitle>
            <CardDescription>
              {loading ? '…' : `${backups.length} result${backups.length === 1 ? '' : 's'}`}
              {' · '}
              Poll every 8s
            </CardDescription>
          </CardHeader>
          <CardContent>
            {loading ? (
              <Skeleton className="h-24 w-full" />
            ) : backups.length === 0 ? (
              <Empty className="border border-dashed py-10">
                <EmptyHeader>
                  <EmptyMedia variant="icon"><DatabaseBackup /></EmptyMedia>
                  <EmptyTitle>No backups</EmptyTitle>
                  <EmptyDescription>No backups. Create one to verify the restore path.</EmptyDescription>
                </EmptyHeader>
                <EmptyContent>
                  <Button type="button" size="sm" onClick={() => void onBackup()}>
                    <DatabaseBackup data-icon="inline-start" />
                    Create backup
                  </Button>
                </EmptyContent>
              </Empty>
            ) : (
              <div className="overflow-x-auto rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>File</TableHead>
                      <TableHead>Status</TableHead>
                      <TableHead>Size</TableHead>
                      <TableHead>Created</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {tableBackups.map((backup) => {
                      const raw = backup.Status || 'pending'
                      const status = raw === 'completed' || raw === 'restored' ? 'active' : raw === 'failed' ? 'failed' : 'pending'
                      return (
                        <TableRow
                          key={backup.ID}
                          className={cn('cursor-pointer', selectedId === backup.ID && 'bg-muted')}
                          onClick={() => setSelectedId(backup.ID)}
                        >
                          <TableCell>
                            <div className="flex flex-col gap-0.5">
                              <span className="font-medium">{backup.Filename}</span>
                              <span className="font-mono text-xs text-muted-foreground">{backup.ID}</span>
                            </div>
                          </TableCell>
                          <TableCell>
                            <Badge variant={backupStatusVariant(status)}>{raw}</Badge>
                          </TableCell>
                          <TableCell>{formatBytes(backup.SizeBytes)}</TableCell>
                          <TableCell className="text-muted-foreground">
                            {new Date(backup.CreatedAt).toLocaleString()}
                          </TableCell>
                        </TableRow>
                      )
                    })}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">
              {selected ? selected.Filename : 'Alerts'}
            </CardTitle>
            <CardDescription>
              {selected
                ? selected.Status
                : 'Node down and failed deploy. Optional: NORIX_ALERT_WEBHOOK_URL.'}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {selected ? (
              <>
                <dl className="grid grid-cols-1 gap-2 text-sm">
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Size</dt><dd>{formatBytes(selected.SizeBytes)}</dd></div>
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Created</dt><dd>{new Date(selected.CreatedAt).toLocaleString()}</dd></div>
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Message</dt><dd>{selected.Message || '—'}</dd></div>
                </dl>
                <div className="flex flex-wrap gap-2">
                  {canDownloadSelected ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={busy === `dl-${selected.ID}`}
                      onClick={() => void onDownload(selected)}
                    >
                      <Download data-icon="inline-start" />
                      {busy === `dl-${selected.ID}` ? '…' : 'Download'}
                    </Button>
                  ) : null}
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={busy === selected.ID || selected.Status === 'failed'}
                    onClick={() => setRestoreConfirmOpen(true)}
                  >
                    {busy === selected.ID ? (
                      <>
                        <Loader2Icon className="size-4 animate-spin" />
                        Restoring…
                      </>
                    ) : (
                      'Restore'
                    )}
                  </Button>
                </div>
                {alerts.length > 0 ? (
                  <AlertsList alerts={alerts.slice(0, 5)} title="Recent alerts" />
                ) : null}
              </>
            ) : (
              <>
                {alerts.length === 0 ? (
                  <p className="text-sm text-muted-foreground">
                    No alerts. For a node.down, stop an agent ~45s.
                  </p>
                ) : (
                  <AlertsList alerts={alerts} />
                )}
                <p className="text-sm text-muted-foreground">Select a backup to download or restore.</p>
              </>
            )}
          </CardContent>
        </Card>
      </div>

      <AlertDialog open={restoreConfirmOpen} onOpenChange={setRestoreConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Restore backup?</AlertDialogTitle>
            <AlertDialogDescription>
              {selected
                ? `Restore ${selected.Filename}? SQL will be applied to the current database.`
                : 'Restore this backup to the current database.'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={!!busy}>Cancel</AlertDialogCancel>
            <AlertDialogAction
              disabled={!selected || !!busy}
              onClick={(event) => {
                event.preventDefault()
                if (selected) void onRestore(selected)
              }}
            >
              Restore
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}

function AlertsList({ alerts, title }: { alerts: AlertItem[]; title?: string }) {
  return (
    <div className="flex flex-col gap-2 border-t pt-4">
      {title ? <h4 className="text-sm font-medium">{title}</h4> : null}
      <ul className="flex flex-col gap-3 text-sm">
        {alerts.map((alert) => (
          <li key={alert.ID}>
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-medium">{alert.Kind}</span>
              <Badge variant={alertSeverityVariant(alert.Severity)}>{alert.Severity}</Badge>
              <Badge variant="outline">{alert.ResourceType || 'system'}</Badge>
            </div>
            <p className="text-muted-foreground">
              {alert.Message} · {new Date(alert.CreatedAt).toLocaleString()}
            </p>
          </li>
        ))}
      </ul>
    </div>
  )
}