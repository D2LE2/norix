import { useEffect, useState } from 'react'
import { ChevronRight, ExternalLink, Loader2Icon } from 'lucide-react'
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
import type { PRPreview } from '../../../gen/v1/preview_pb'
import { destroyPreview, listPreviews } from '../services/previews-api'
import { useLocale } from '../../../shared/i18n'

function statusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = (status || '').toLowerCase()
  if (key === 'ready' || key === 'active' || key === 'running') return 'default'
  if (key === 'destroyed') return 'secondary'
  if (key === 'failed') return 'destructive'
  if (key === 'building' || key === 'pending') return 'outline'
  return 'outline'
}

export function PreviewDetailPage() {
  const { t } = useLocale()
  const { previewId = '' } = useParams()
  const navigate = useNavigate()
  const [preview, setPreview] = useState<PRPreview | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [actionBusy, setActionBusy] = useState(false)
  const [destroyConfirmOpen, setDestroyConfirmOpen] = useState(false)

  async function refresh() {
    const items = await listPreviews('')
    const found = items.find((item) => item.id === previewId) ?? null
    setPreview(found)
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
          setError(cause instanceof Error ? cause.message : 'Could not load preview')
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    const timer = window.setInterval(() => {
      void refresh().catch(() => { /* keep */ })
    }, 4000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [previewId])

  async function onDestroy() {
    if (!preview) return
    setActionBusy(true)
    setError('')
    try {
      await destroyPreview(preview)
      setNotice('Preview marked as destroyed')
      setDestroyConfirmOpen(false)
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not destroy preview')
    } finally {
      setActionBusy(false)
    }
  }

  if (loading && !preview) {
    return (
      <section className="flex flex-col gap-4">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2Icon className="size-4 animate-spin" aria-hidden />
          <span>{t('common.loading')}</span>
        </div>
      </section>
    )
  }

  if (!preview) {
    return (
      <section className="flex flex-col gap-4">
        <p className="text-sm text-muted-foreground">{error || 'Preview not found'}</p>
        <Button type="button" variant="outline" onClick={() => navigate('/previews')}>
          {t('common.back')}
        </Button>
      </section>
    )
  }

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3">
        <nav className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground" aria-label="Breadcrumb">
          <Link className="hover:text-foreground" to="/previews">
            Previews
          </Link>
          <ChevronRight className="size-3.5" aria-hidden />
          <span className="font-medium text-foreground">{preview.repo}</span>
        </nav>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-2xl font-semibold tracking-tight">{preview.repo}</h1>
          <Badge variant={statusVariant(preview.status || 'pending')}>{preview.status || 'pending'}</Badge>
        </div>
        <p className="text-sm text-muted-foreground">PR #{preview.prNumber}</p>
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
              <dt className="text-muted-foreground">URL</dt>
              <dd className="max-w-[70%] truncate text-right">{preview.previewUrl || '—'}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">Project</dt>
              <dd className="font-mono text-xs">{preview.projectId || '—'}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">ID</dt>
              <dd className="font-mono text-xs">{preview.id}</dd>
            </div>
          </dl>
          <div className="flex flex-wrap gap-2 pt-2">
            {preview.previewUrl ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => window.open(preview.previewUrl, '_blank', 'noopener,noreferrer')}
              >
                <ExternalLink data-icon="inline-start" />
                Open URL
              </Button>
            ) : null}
            <Button
              type="button"
              size="sm"
              variant="destructive"
              disabled={actionBusy || preview.status === 'destroyed'}
              onClick={() => setDestroyConfirmOpen(true)}
            >
              {actionBusy ? <Loader2Icon className="size-4 animate-spin" /> : null}
              Destroy
            </Button>
          </div>
        </CardContent>
      </Card>

      <AlertDialog open={destroyConfirmOpen} onOpenChange={setDestroyConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Destroy preview?</AlertDialogTitle>
            <AlertDialogDescription>
              Mark {preview.repo} PR #{preview.prNumber} as destroyed.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={actionBusy}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={actionBusy}
              onClick={(event) => {
                event.preventDefault()
                void onDestroy()
              }}
            >
              Destroy
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}
