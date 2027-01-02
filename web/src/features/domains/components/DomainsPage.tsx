import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Globe, Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useLocale } from '../../../shared/i18n'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { useList } from '../../../shared/ui/useList'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import '../../../shared/i18n/domain-proof'
import { domainState } from '../lib/domain-state'
import { listDomainPages, type DomainPage } from '../services/domain-page-api'
import { DomainProofSetting } from './DomainProof'

// Each look asks the DNS for every domain.
const REFRESH_MS = 10_000

export function DomainsPage() {
  const { t, apiError } = useLocale()
  const [domains, setDomains] = useState<DomainPage[] | null>(null)
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    try {
      setDomains(await listDomainPages())
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

  useEffect(() => {
    const look = () => {
      if (!document.hidden) void refresh()
    }
    const first = window.setTimeout(look)
    const timer = window.setInterval(look, REFRESH_MS)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
    }
  }, [refresh])

  const list = useList(domains ?? [], (domain) => `${domain.hostname} ${domain.app_name}`, t('domains.search'))

  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="nx-title">{t('nav.domains')}</h1>
          <p className="text-sm text-fg-dim">{t('domains.subtitle')}</p>
        </div>
        {domains?.length ? (
          <Button asChild size="lg">
            <Link to="/domains/new"><Plus data-icon="inline-start" aria-hidden />{t('app.domains.add')}</Link>
          </Button>
        ) : null}
      </header>
      {error ? <ErrorState what={t('nav.domains')} message={error} onRetry={() => void refresh()} /> : null}
      {!domains ? (
        error ? null : <LoadingRows rows={3} columns={3} />
      ) : domains.length ? (
        <div className="flex flex-col gap-4">
          {list.search}
          {list.nothing ?? (
            <div className="nx-card">
              <div className="nx-well nx-well--flush">
                <table className="nx-table nx-table--stack">
                  <thead>
                    <tr>
                      <th scope="col">{t('infra.domain.kind')}</th>
                      <th scope="col">{t('domains.opens')}</th>
                      <th scope="col">{t('ui.state')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {list.shown.map((domain) => {
                      const state = domainState(domain)
                      return (
                        <tr key={domain.id}>
                          <td className="nx-cell-primary">
                            <Link to={`/domains/${domain.id}`} className="flex items-center gap-3 hover:underline">
                              <span className="nx-tile" aria-hidden><Globe /></span>
                              <span className="min-w-0 [overflow-wrap:anywhere]">{domain.hostname}</span>
                            </Link>
                          </td>
                          <td data-label={t('domains.opens')}>
                            <Link to={`/projects/${domain.project_id}/workloads/${domain.app_id}`} className="hover:underline [overflow-wrap:anywhere]">{domain.app_name}</Link>
                          </td>
                          <td data-label={t('ui.state')}><StatusBadge tone={state.tone} label={t(state.label)} /></td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
              {list.pages}
            </div>
          )}
        </div>
      ) : (
        <ResourceEmpty framed icon={<Globe />} title={t('domains.emptyTitle')} description={t('domains.emptyDesc')} actionLabel={t('app.domains.add')} actionHref="/domains/new" />
      )}
      <DomainProofSetting />
    </section>
  )
}
