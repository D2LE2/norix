import { useEffect, useState } from 'react'
import { ChevronRight, Loader2Icon } from 'lucide-react'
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
import type { Sandbox } from '../../../gen/v1/sandbox_pb'
import { destroySandbox, listSandboxes } from '../services/sandboxes-api'
import { useLocale } from '../../../shared/i18n'

function statusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = (status || '').toLowerCase()
  if (key === 'running' || key === 'ready') return 'default'
  if (key === 'failed') return 'destructive'
  if (key === 'pending') return 'secondary'
  return 'outline'
}

export function SandboxDetailPage() {
  const { t } = useLocale()
  const { sandboxId = '' } = useParams()
  const navigate = useNavigate()
  const [sandbox, setSandbox] = useState<Sandbox | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [actionBusy, setActionBusy] = useState(false)
  const [destroyConfirmOpen, setDestroyConfirmOpen] = useState(false)

  async function refresh() {
    const items = await listSandboxes('')
    const found = items.find((item) => item.id === sandboxId) ?? null
    setSandbox(found)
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
          setError(cause instanceof Error ? cause.message : 'Could not load sandbox')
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
  }, [sandboxId])

  async function onDestroy() {
    if (!sandbox) return
    setActionBusy(true)
    setError('')
    try {
      await destroySandbox(sandbox.id)
      setNotice('Sandbox destruction requested')
      setDestroyConfirmOpen(false)
      navigate('/sandboxes')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not destroy sandbox')
    } finally {
      setActionBusy(false)
    }
  }

  if (loading && !sandbox) {
    return (
      <section className="flex flex-col gap-4">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2Icon className="size-4 animate-spin" aria-hidden />
          <span>{t('common.loading')}</span>
        </div>
      </section>
    )
  }

  if (!sandbox) {
    return (
      <section className="flex flex-col gap-4">
        <p className="text-sm text-muted-foreground">{error || 'Sandbox not found'}</p>
        <Button type="button" variant="outline" onClick={() => navigate('/sandboxes')}>
          {t('common.back')}
        </Button>
      </section>
    )
  }

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3">
        <nav className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground" aria-label="Breadcrumb">
          <Link className="hover:text-foreground" to="/sandboxes">
            Sandboxes
          </Link>
          <ChevronRight className="size-3.5" aria-hidden />
          <span className="font-medium text-foreground">{sandbox.name}</span>
        </nav>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-2xl font-semibold tracking-tight">{sandbox.name}</h1>
          <Badge variant={statusVariant(sandbox.status || 'pending')}>{sandbox.status || 'pending'}</Badge>
        </div>
        <p className="text-sm text-muted-foreground">
          {sandbox.template || 'default'} · TTL {sandbox.ttlSeconds}s
        </p>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? <p className="text-sm text-muted-foreground" role="status">{notice}</p> : null}

      <Card>
        <CardContent className="flex flex-col gap-3 pt-6 text-sm">
          <dl className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <DetailRow label="Template" value={sandbox.template || '—'} />
            <DetailRow label="TTL" value={`${sandbox.ttlSeconds}s`} />
            <DetailRow label="CPU" value={`${sandbox.cpu} vCPU`} />
            <DetailRow label="Memory" value={`${sandbox.memoryMb} MB`} />
            <DetailRow label="Egress" value={sandbox.egressMode || '—'} />
            <DetailRow label="Pool" value={sandbox.poolReady ? 'ready' : 'no'} />
            <DetailRow label="Project" value={sandbox.projectId || '—'} mono />
            <DetailRow label="ID" value={sandbox.id} mono />
          </dl>
          <div className="pt-2">
            <Button
              type="button"
              size="sm"
              variant="destructive"
              disabled={actionBusy}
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
            <AlertDialogTitle>Destroy sandbox?</AlertDialogTitle>
            <AlertDialogDescription>
              Tear down {sandbox.name}. This cannot be undone.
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

function DetailRow({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="flex justify-between gap-2">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className={mono ? 'break-all font-mono text-xs' : undefined}>{value}</dd>
    </div>
  )
}
