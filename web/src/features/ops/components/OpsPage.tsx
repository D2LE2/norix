import { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { DatabaseBackup, Loader2Icon, RefreshCw } from 'lucide-react'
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
  listAlerts,
  listBackups,
  type AlertItem,
} from '../services/ops-api'
import { useLocale } from '../../../shared/i18n'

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
  const { t } = useLocale()
  const navigate = useNavigate()
  const [backups, setBackups] = useState<Awaited<ReturnType<typeof listBackups>>>([])
  const [alerts, setAlerts] = useState<AlertItem[]>([])
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState('')

  async function refresh() {
    try {
      const [backupItems, alertItems] = await Promise.all([listBackups(), listAlerts()])
      setBackups(backupItems)
      setAlerts(alertItems)
      setError('')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not load backups')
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
      if (result.backup?.ID) navigate(`/ops/backups/${encodeURIComponent(result.backup.ID)}`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Backup failed')
    } finally {
      setBusy('')
    }
  }

  const completed = backups.filter((item) => item.Status === 'completed' || item.Status === 'restored')
  const lastBackup = completed[0]
  const tableBackups = useMemo(() => backups, [backups])

  const metrics = [
    { label: t('ops.metric.backups'), value: loading ? null : String(completed.length) },
    { label: t('ops.metric.lastSize'), value: lastBackup ? formatBytes(lastBackup.SizeBytes) : '—' },
    { label: t('ops.metric.openAlerts'), value: loading ? null : String(alerts.length) },
    { label: t('ops.metric.totalFiles'), value: loading ? null : String(backups.length) },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">{t('ops.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('ops.subtitle')}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" type="button" onClick={() => void refresh()}>
            <RefreshCw data-icon="inline-start" />
            {t('ops.refresh')}
          </Button>
          <Button type="button" size="sm" disabled={busy === 'backup'} onClick={() => void onBackup()}>
            {busy === 'backup' ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : <DatabaseBackup data-icon="inline-start" />}
            {busy === 'backup' ? t('ops.creatingBackup') : t('ops.createBackup')}
          </Button>
        </div>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? <p className="text-sm text-muted-foreground" role="status">{notice}</p> : null}

      <Alert>
        <AlertTitle>{t('ops.title')}</AlertTitle>
        <AlertDescription>{t('ops.scopeNote')}</AlertDescription>
      </Alert>

      {busy === 'backup' ? (
        <Alert>
          <AlertTitle>{t('ops.backupAlertTitle')}</AlertTitle>
          <AlertDescription>{t('ops.backupAlertDesc')}</AlertDescription>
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
              Click a row for download / restore · poll 8s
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
                          className="cursor-pointer"
                          onClick={() => navigate(`/ops/backups/${encodeURIComponent(backup.ID)}`)}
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
            <CardTitle className="text-base">Alerts</CardTitle>
            <CardDescription>
              Node down and failed deploy. Optional: NORIX_ALERT_WEBHOOK_URL.
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {alerts.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No alerts. For a node.down, stop an agent ~45s.
              </p>
            ) : (
              <AlertsList alerts={alerts} />
            )}
          </CardContent>
        </Card>
      </div>
    </section>
  )
}

function AlertsList({ alerts }: { alerts: AlertItem[] }) {
  return (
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
  )
}
