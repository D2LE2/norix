import { useEffect, useState } from 'react'
import { ChevronRight, Loader2Icon } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import type { NodeNetworkStatus } from '../../../gen/v1/agent_pb'
import { getNetworkStatus } from '../services/network-api'
import { useLocale } from '../../../shared/i18n'

function statusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = (status || '').toLowerCase()
  if (key === 'ready' || key === 'online') return 'default'
  if (key === 'pending' || key === 'degraded') return 'secondary'
  if (key === 'failed') return 'destructive'
  return 'outline'
}

export function NetworkNodeDetailPage() {
  const { t } = useLocale()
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
          setError(cause instanceof Error ? cause.message : 'Could not load mesh node')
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
        <p className="text-sm text-muted-foreground">{error || 'Mesh node not found'}</p>
        <Button type="button" variant="outline" onClick={() => navigate('/network')}>
          {t('common.back')}
        </Button>
      </section>
    )
  }

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3">
        <nav className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground" aria-label="Breadcrumb">
          <Link className="hover:text-foreground" to="/network">
            Network
          </Link>
          <ChevronRight className="size-3.5" aria-hidden />
          <span className="font-medium text-foreground">{node.name}</span>
        </nav>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-2xl font-semibold tracking-tight">{node.name}</h1>
          <Badge variant={statusVariant(node.networkStatus || 'pending')}>
            {node.networkStatus || 'pending'}
          </Badge>
        </div>
        <p className="text-sm text-muted-foreground">WireGuard mesh node</p>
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
              <dt className="text-muted-foreground">Status</dt>
              <dd>{node.networkStatus || 'pending'}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">WG</dt>
              <dd className="font-mono text-xs">{node.wgAddress || '—'}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">Node ID</dt>
              <dd className="font-mono text-xs">{node.nodeId}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">Error</dt>
              <dd>{node.lastError || '—'}</dd>
            </div>
          </dl>
        </CardContent>
      </Card>
    </section>
  )
}
