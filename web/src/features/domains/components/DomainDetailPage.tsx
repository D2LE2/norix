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
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { domainPublicUrl } from '../../../shared/lib/edge'
import type { DomainRoute } from '../../../gen/v1/workload_pb'
import { assignDomain, listDomains, unassignDomain } from '../services/domains-api'
import {
  domainStatusLabel,
  domainStatusVariant,
  domainTlsPhase,
  isDomainInProgress,
  type DomainTlsPhase,
} from '../lib/domain-display'
import { useLocale, type MessageKey } from '../../../shared/i18n'

const PHASE_COPY: Record<DomainTlsPhase, MessageKey> = {
  queued: 'domains.phase.queued',
  edge: 'domains.phase.edge',
  tls: 'domains.phase.tls',
  active: 'domains.phase.active',
  failed: 'domains.phase.failed',
  deleting: 'domains.phase.deleting',
}

const POLL_MS = 3000

export function DomainDetailPage() {
  const { t } = useLocale()
  const { domainId = '' } = useParams()
  const navigate = useNavigate()
  const [route, setRoute] = useState<DomainRoute | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [actionBusy, setActionBusy] = useState(false)
  const [removeConfirmOpen, setRemoveConfirmOpen] = useState(false)

  async function refreshRoute() {
    const routes = await listDomains()
    const found = routes.find((item) => item.id === domainId) ?? null
    setRoute(found)
    return found
  }

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
      setLoading(true)
      try {
        await refreshRoute()
      } catch (cause) {
        if (!cancelled) {
          setError(cause instanceof Error ? cause.message : 'Could not load domain')
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    return () => {
      cancelled = true
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reload when domain id changes
  }, [domainId])

  // Poll only while edge/TLS is in progress; stop on active or failed.
  useEffect(() => {
    if (!route || !isDomainInProgress(route.status)) return
    const timer = window.setInterval(() => {
      void listDomains()
        .then((routes) => {
          setRoute(routes.find((item) => item.id === domainId) ?? null)
        })
        .catch(() => { /* keep last good snapshot */ })
    }, POLL_MS)
    return () => window.clearInterval(timer)
  }, [domainId, route?.status])

  async function onRetry() {
    if (!route) return
    setActionBusy(true)
    setError('')
    setNotice('')
    try {
      await assignDomain({
        workloadId: route.workloadId,
        hostname: route.hostname,
        tlsMode: route.tlsMode || 'internal',
      })
      setNotice(t('domains.retryQueued', { hostname: route.hostname }))
      await refreshRoute()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not retry')
    } finally {
      setActionBusy(false)
    }
  }

  async function onRemove() {
    if (!route) return
    setActionBusy(true)
    setError('')
    try {
      await unassignDomain(route.id)
      setRemoveConfirmOpen(false)
      navigate('/domains')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not delete')
    } finally {
      setActionBusy(false)
    }
  }

  if (loading && !route) {
    return (
      <section className="flex flex-col gap-4">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2Icon className="size-4 animate-spin" aria-hidden />
          <span>{t('common.loading')}</span>
        </div>
      </section>
    )
  }

  if (!route) {
    return (
      <section className="flex flex-col gap-4">
        <p className="text-sm text-muted-foreground">{error || t('domains.notFound')}</p>
        <Button type="button" variant="outline" onClick={() => navigate('/domains')}>
          {t('common.back')}
        </Button>
      </section>
    )
  }

  const status = domainStatusLabel(route.status)
  const phase = domainTlsPhase(route.status, route.tlsMode)
  const inProgress = isDomainInProgress(route.status)
  const lastError = (route.lastError || '').trim()
  const showRetry = status !== 'active' && status !== 'deleting'

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3">
        <nav className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground" aria-label="Breadcrumb">
          <Link className="hover:text-foreground" to="/domains">
            {t('domains.title')}
          </Link>
          <ChevronRight className="size-3.5" aria-hidden />
          <span className="font-medium text-foreground">{route.hostname}</span>
        </nav>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-2xl font-semibold tracking-tight">{route.hostname}</h1>
          <Badge variant={domainStatusVariant(route.status)}>{status}</Badge>
          {inProgress ? (
            <span className="inline-flex items-center gap-1.5 text-sm text-muted-foreground" role="status">
              <Loader2Icon className="size-3.5 animate-spin" aria-hidden />
              {t('domains.polling')}
            </span>
          ) : null}
        </div>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? (
        <p className="text-sm text-muted-foreground" role="status">
          {notice}
        </p>
      ) : null}

      {inProgress ? (
        <Alert>
          <AlertTitle>{t('domains.phaseTitle')}</AlertTitle>
          <AlertDescription>{t(PHASE_COPY[phase])}</AlertDescription>
        </Alert>
      ) : null}

      {status === 'failed' && lastError ? (
        <Alert variant="destructive">
          <AlertTitle>{t('domains.lastErrorTitle')}</AlertTitle>
          <AlertDescription>{lastError}</AlertDescription>
        </Alert>
      ) : null}

      {inProgress && lastError ? (
        <Alert variant="destructive">
          <AlertTitle>{t('domains.lastErrorWhilePending')}</AlertTitle>
          <AlertDescription>{lastError}</AlertDescription>
        </Alert>
      ) : null}

      <Card>
        <CardContent className="flex flex-col gap-4 pt-6">
          <dl className="grid grid-cols-1 gap-2 text-sm">
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">{t('domains.field.tlsMode')}</dt>
              <dd>{route.tlsMode || 'auto'}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">{t('domains.field.tlsPhase')}</dt>
              <dd>{t(PHASE_COPY[phase])}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">{t('domains.field.generation')}</dt>
              <dd>{String(route.edgeGeneration)}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">{t('domains.field.workload')}</dt>
              <dd className="font-mono text-xs">{route.workloadId}</dd>
            </div>
          </dl>
          <div className="flex flex-wrap gap-2">
            {status === 'active' ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => window.open(domainPublicUrl(route.hostname, route.httpsUrl), '_blank', 'noopener,noreferrer')}
              >
                <ExternalLink data-icon="inline-start" />
                {t('domains.openHttps')}
              </Button>
            ) : null}
            {showRetry ? (
              <Button type="button" size="sm" variant="outline" disabled={actionBusy} onClick={() => void onRetry()}>
                {actionBusy ? <Loader2Icon className="size-4 animate-spin" /> : null}
                {t('domains.retry')}
              </Button>
            ) : null}
            <Button type="button" size="sm" variant="destructive" disabled={actionBusy} onClick={() => setRemoveConfirmOpen(true)}>
              {t('common.delete')}
            </Button>
          </div>
        </CardContent>
      </Card>

      <AlertDialog open={removeConfirmOpen} onOpenChange={setRemoveConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('domains.removeTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('domains.removeBody', { hostname: route.hostname })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={actionBusy}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              disabled={actionBusy}
              onClick={(event) => {
                event.preventDefault()
                void onRemove()
              }}
            >
              {t('common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}
