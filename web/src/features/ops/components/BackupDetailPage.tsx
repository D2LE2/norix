import { useEffect, useState } from 'react'
import { ChevronRight, Download, Loader2Icon } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router-dom'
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
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  downloadBackup,
  listBackups,
  restoreBackup,
  type BackupItem,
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

export function BackupDetailPage() {
  const { t } = useLocale()
  const { backupId = '' } = useParams()
  const navigate = useNavigate()
  const [backup, setBackup] = useState<BackupItem | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState('')
  const [restoreConfirmOpen, setRestoreConfirmOpen] = useState(false)

  async function refresh() {
    const items = await listBackups()
    const found = items.find((item) => item.ID === backupId) ?? null
    setBackup(found)
    return found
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
          setError(cause instanceof Error ? cause.message : 'Could not load backup')
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    const timer = window.setInterval(() => {
      void refresh().catch(() => { /* keep */ })
    }, 8000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [backupId])

  async function onRestore() {
    if (!backup) return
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

  async function onDownload() {
    if (!backup) return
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

  if (loading && !backup) {
    return (
      <section className="flex flex-col gap-4">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2Icon className="size-4 animate-spin" aria-hidden />
          <span>{t('common.loading')}</span>
        </div>
      </section>
    )
  }

  if (!backup) {
    return (
      <section className="flex flex-col gap-4">
        <p className="text-sm text-muted-foreground">{error || 'Backup not found'}</p>
        <Button type="button" variant="outline" onClick={() => navigate('/ops')}>
          {t('common.back')}
        </Button>
      </section>
    )
  }

  const canDownload = backup.Status === 'completed' || backup.Status === 'restored'

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3">
        <nav className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground" aria-label="Breadcrumb">
          <Link className="hover:text-foreground" to="/ops">
            {t('ops.breadcrumb')}
          </Link>
          <ChevronRight className="size-3.5" aria-hidden />
          <span className="font-medium text-foreground">{backup.Filename}</span>
        </nav>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-2xl font-semibold tracking-tight">{backup.Filename}</h1>
          <Badge variant={backupStatusVariant(backup.Status || 'pending')}>{backup.Status || 'pending'}</Badge>
        </div>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? <p className="text-sm text-muted-foreground" role="status">{notice}</p> : null}

      <Card>
        <CardContent className="flex flex-col gap-3 pt-6 text-sm">
          <dl className="grid grid-cols-1 gap-2">
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">Size</dt>
              <dd>{formatBytes(backup.SizeBytes)}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">Created</dt>
              <dd>{new Date(backup.CreatedAt).toLocaleString()}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">Message</dt>
              <dd>{backup.Message || '—'}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">ID</dt>
              <dd className="font-mono text-xs">{backup.ID}</dd>
            </div>
          </dl>
          <div className="flex flex-wrap gap-2 pt-2">
            {canDownload ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busy === `dl-${backup.ID}`}
                onClick={() => void onDownload()}
              >
                <Download data-icon="inline-start" />
                {busy === `dl-${backup.ID}` ? '…' : t('ops.download')}
              </Button>
            ) : null}
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!!busy || backup.Status === 'failed'}
              onClick={() => setRestoreConfirmOpen(true)}
            >
              {busy === backup.ID ? (
                <>
                  <Loader2Icon className="size-4 animate-spin" />
                  {t('ops.restoring')}
                </>
              ) : (
                t('ops.restore')
              )}
            </Button>
          </div>
        </CardContent>
      </Card>

      <AlertDialog open={restoreConfirmOpen} onOpenChange={setRestoreConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('ops.restoreTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('ops.restoreDesc', { file: backup.Filename })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={!!busy}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={!!busy}
              onClick={(event) => {
                event.preventDefault()
                void onRestore()
              }}
            >
              {t('ops.restore')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}
