import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import type { Workload } from '../../../../gen/v1/workload_pb'
import { useLocale } from '../../../../shared/i18n'
import { LayerCard } from '../../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../../shared/ui/States'
import { StatusBadge } from '../../../../shared/ui/StatusBadge'
import { DomainForm } from '../../../domains/components/DomainForm'
import { domainState } from '../../../domains/lib/domain-state'
import { listDomainPages, type DomainPage } from '../../../domains/services/domain-page-api'

export function AppDomains({ app }: { app: Workload }) {
  const { t, apiError } = useLocale()
  const [items, setItems] = useState<DomainPage[] | null>(null)
  const [error, setError] = useState('')
  const { id } = app

  const refresh = useCallback(async () => {
    try {
      setItems((await listDomainPages()).filter((item) => item.app_id === id))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [id, apiError])
  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    return () => window.clearTimeout(first)
  }, [refresh])

  return (
    <>
      {error ? <ErrorState what={t('nav.domains')} message={error} onRetry={() => void refresh()} /> : !items ? <LoadingRows rows={2} /> : null}
      {items?.length ? (
        <LayerCard flush title={t('nav.domains')}>
          <ul className="divide-y divide-[var(--nx-divider)]">
            {items.map((item) => (
              <li key={item.id}>
                <Link to={`/domains/${item.id}`} className="flex flex-wrap items-center justify-between gap-3 px-(--nx-pad) py-3 text-sm hover:bg-hover">
                  <strong className="min-w-0 [overflow-wrap:anywhere]">{item.hostname}</strong>
                  <StatusBadge tone={domainState(item).tone} label={t(domainState(item).label)} />
                </Link>
              </li>
            ))}
          </ul>
        </LayerCard>
      ) : null}
      <LayerCard title={t('app.domains.add')} description={t('app.domains.hint')}>
        <DomainForm appId={id} />
      </LayerCard>
    </>
  )
}
