import { useEffect, useState } from 'react'
import { ChevronRight, Loader2Icon } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import type { NodeNetworkStatus } from '../../../gen/v1/agent_pb'
import { getNetworkStatus } from '../services/network-api'
import { useLocale } from '../../../shared/i18n'
import { StatusBadge } from '../../../shared/ui/StatusBadge'

export function NetworkNodeDetailPage() {
  const { t, apiError } = useLocale()
  const { nodeId = '' } = useParams()
  const navigate = useNavigate()
  const [node, setNode] = useState<NodeNetworkStatus | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
      setLoading(true)
      try {
        const status = await getNetworkStatus()
        if (!cancelled) {
          const found = status.nodes.find((item) => item.nodeId === nodeId) ?? null
          setNode(found)
        }
      } catch (cause) {
        if (!cancelled) {
          setError(apiError(cause))
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    const timer = window.setInterval(() => {
      void getNetworkStatus()
        .then((status) => {
          setNode(status.nodes.find((item) => item.nodeId === nodeId) ?? null)
        })
        .catch(() => { /* keep */ })
    }, 5000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [nodeId])

  if (loading && !node) {
    return (
      <section className="flex flex-col gap-4">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2Icon className="size-4 animate-spin" aria-hidden />
          <span>{t('common.loading')}</span>
        </div>
      </section>
    )
  }

  if (!node) {
    return (
      <section className="flex flex-col gap-4">
        <p className="text-sm text-muted-foreground">{error || t('nodes.missing')}</p>
        <Button type="button" variant="outline" onClick={() => navigate('/network')}>
          {t('common.back')}
        </Button>
      </section>
    )
  }

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3">
        <nav className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground" aria-label={t('ui.breadcrumb')}>
          <Link className="hover:text-foreground" to="/network">
            {t('network.title')}
          </Link>
          <ChevronRight className="size-3.5" aria-hidden />
          <span className="font-medium text-foreground">{node.name}</span>
        </nav>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="nx-title">{node.name}</h1>
          <StatusBadge status={node.networkStatus || 'pending'} />
        </div>
        <p className="text-sm text-muted-foreground">{t('network.nodeKind')}</p>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <Card>
        <CardContent className="flex flex-col gap-3 pt-6 text-sm">
          <dl className="grid grid-cols-1 gap-2">
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">{t('ui.state')}</dt>
              <dd><StatusBadge status={node.networkStatus || 'pending'} /></dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">{t('network.address')}</dt>
              <dd className="font-mono text-xs">{node.wgAddress || '—'}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">{t('network.nodeId')}</dt>
              <dd className="font-mono text-xs">{node.nodeId}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">{t('ui.error')}</dt>
              <dd>{node.lastError || '—'}</dd>
            </div>
          </dl>
        </CardContent>
      </Card>
    </section>
  )
}
