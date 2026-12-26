import { useEffect, useState } from 'react'
import { ChevronRight, Loader2Icon } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import type { EgressPolicy } from '../../../gen/v1/agent_pb'
import { listEgressPolicies } from '../services/network-api'
import { useLocale } from '../../../shared/i18n'
import { modeLabel } from '../lib/mode'

function statusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = (status || '').toLowerCase()
  if (key === 'allow') return 'default'
  if (key === 'deny') return 'destructive'
  return 'outline'
}

export function NetworkPolicyDetailPage() {
  const { t } = useLocale()
  const { policyId = '' } = useParams()
  const navigate = useNavigate()
  const [policy, setPolicy] = useState<EgressPolicy | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
      setLoading(true)
      try {
        const policies = await listEgressPolicies()
        if (!cancelled) {
          const found =
            policies.find((item) => (item.id || item.workloadId) === policyId) ?? null
          setPolicy(found)
        }
      } catch (cause) {
        if (!cancelled) {
          setError(cause instanceof Error ? cause.message : 'Could not load policy')
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    return () => {
      cancelled = true
    }
  }, [policyId])

  if (loading && !policy) {
    return (
      <section className="flex flex-col gap-4">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2Icon className="size-4 animate-spin" aria-hidden />
          <span>{t('common.loading')}</span>
        </div>
      </section>
    )
  }

  if (!policy) {
    return (
      <section className="flex flex-col gap-4">
        <p className="text-sm text-muted-foreground">{error || 'This limit does not exist'}</p>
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
          <span className="font-medium text-foreground">Internet access</span>
        </nav>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-2xl font-semibold tracking-tight font-mono text-lg">{policy.workloadId}</h1>
          <Badge variant={statusVariant(policy.mode || 'allow')}>{t(modeLabel(policy.mode))}</Badge>
        </div>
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
              <dt className="text-muted-foreground">Mode</dt>
              <dd>{t(modeLabel(policy.mode))}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-muted-foreground">ID</dt>
              <dd className="font-mono text-xs">{policy.id || '—'}</dd>
            </div>
            <div className="flex flex-col gap-1">
              <dt className="text-muted-foreground">Allowed addresses</dt>
              <dd className="break-all font-mono text-xs">
                {policy.allowlist.length > 0 ? policy.allowlist.join(', ') : '—'}
              </dd>
            </div>
          </dl>
          <p className="text-muted-foreground">Applied in nftables when apply is active.</p>
        </CardContent>
      </Card>
    </section>
  )
}
