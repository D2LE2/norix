import { useEffect, useState } from 'react'
import { ChevronRight, Loader2Icon } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import type { Sandbox } from '../../../gen/v1/sandbox_pb'
import { destroySandbox, listSandboxes } from '../services/sandboxes-api'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { StatusBadge } from '../../../shared/ui/StatusBadge'

export function SandboxDetailPage() {
  const { t, apiError } = useLocale()
  const { sandboxId = '' } = useParams()
  const navigate = useNavigate()
  const [sandbox, setSandbox] = useState<Sandbox | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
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
          setError(apiError(cause))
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
        <p className="text-sm text-muted-foreground">{error || t('sandboxes.missing')}</p>
        <Button type="button" variant="outline" onClick={() => navigate('/sandboxes')}>
          {t('common.back')}
        </Button>
      </section>
    )
  }

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3">
        <nav className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground" aria-label={t('ui.breadcrumb')}>
          <Link className="hover:text-foreground" to="/sandboxes">
            {t('sandboxes.title')}
          </Link>
          <ChevronRight className="size-3.5" aria-hidden />
          <span className="font-medium text-foreground">{sandbox.name}</span>
        </nav>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="nx-title">{sandbox.name}</h1>
          <StatusBadge status={sandbox.status || 'pending'} />
        </div>
        <p className="text-sm text-muted-foreground">
          {sandbox.template || 'default'} {t('sandboxes.ttlPart')} {sandbox.ttlSeconds}s
        </p>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <Card>
        <CardContent className="flex flex-col gap-3 pt-6 text-sm">
          <dl className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <DetailRow label={t('sandboxes.template')} value={sandbox.template || '—'} />
            <DetailRow label={t('sandboxes.ttl')} value={`${sandbox.ttlSeconds}s`} />
            <DetailRow label={t('ui.cpu')} value={`${sandbox.cpu} vCPU`} />
            <DetailRow label={t('ui.memory')} value={`${sandbox.memoryMb} MB`} />
            <DetailRow label={t('network.egressPolicy')} value={sandbox.egressMode || '—'} />
            <DetailRow label={t('sandboxes.pool')} value={sandbox.poolReady ? 'ready' : 'no'} />
            <DetailRow label={t('ui.project')} value={sandbox.projectId || '—'} mono />
            <DetailRow label="ID" value={sandbox.id} mono />
          </dl>
          <div className="pt-2">
            <Button
              type="button"
              size="sm"
              variant="destructive"
              onClick={() => setDestroyConfirmOpen(true)}
            >
              {t('destroy.action')}
            </Button>
          </div>
        </CardContent>
      </Card>

      <ConfirmDestructiveDialog
        open={destroyConfirmOpen}
        onOpenChange={setDestroyConfirmOpen}
        title={t('destroy.sandboxTitle')}
        description={t('destroy.sandboxBody', { name: sandbox.name })}
        actionLabel={t('destroy.action')}
        onConfirm={() => destroySandbox(sandbox.id)}
        success={t('destroy.sandbox', { name: sandbox.name })}
        onDone={() => navigate('/sandboxes')}
      />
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
