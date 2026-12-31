import { useCallback, useState } from 'react'
import { Plus, Send } from 'lucide-react'
import { Link } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { Role } from '../../../gen/v1/auth_pb'
import type { LogDrain } from '../../../gen/v1/metrics_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { sessionStore } from '../../auth/services/session'
import { drainReason, drainScope, drainState, failingNodes } from '../lib/drain'
import { listDrains, listPlaces, type Place } from '../services/outside-api'
import { DrainForm } from './DrainForm'
import { Back, SigningKey } from './parts'

const REFRESH_MS = 5000

/** Where the logs and the metrics of the apps go, outside of Norix (#481). */
export function DrainsPage() {
  const { t, locale, apiError } = useLocale()
  const [data, setData] = useState<{ drains: LogDrain[]; places: Place[] } | null>(null)
  const [error, setError] = useState('')
  const [adding, setAdding] = useState(false)
  const [key, setKey] = useState('')
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  const refresh = useCallback(async () => {
    try {
      const [drains, places] = await Promise.all([listDrains(), listPlaces()])
      setData({ drains, places })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, REFRESH_MS)
  const close = () => { setAdding(false); setKey('') }

  return (
    <section className="flex flex-col gap-6">
      <Back to="/observability" label={t('nav.observability')} />
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h1 className="nx-title">{t('drains.title')}</h1>
          <p className="text-sm text-fg-dim">{t('drains.subtitle')}</p>
        </div>
        {canChange && data?.drains.length ? <Button type="button" size="lg" onClick={() => setAdding(true)}><Plus data-icon="inline-start" aria-hidden />{t('outside.add')}</Button> : null}
      </header>
      {error ? <ErrorState what={t('drains.title')} message={error} onRetry={() => void refresh()} /> : null}
      {!data ? (
        error ? null : <LoadingRows rows={3} columns={3} />
      ) : data.drains.length ? (
        <LayerCard flush aria-label={t('drains.title')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('outside.destination')}</th>
                <th scope="col">{t('drains.apps')}</th>
                <th scope="col">{t('ui.state')}</th>
              </tr>
            </thead>
            <tbody>
              {data.drains.map((drain) => {
                const state = drainState(drain)
                const problem = failingNodes(drain)[0]
                return (
                  <tr key={drain.id}>
                    <td className="nx-cell-primary">
                      <Link to={`/observability/outside/${drain.id}`} className="group flex items-center gap-3">
                        <span className="nx-tile" aria-hidden><Send /></span>
                        <span className="min-w-0 [overflow-wrap:anywhere]">
                          <span className="block group-hover:underline">{drain.name}</span>
                          <span className="block text-xs font-normal text-fg-dim">{t(`outside.kind.${drain.kind}` as MessageKey)}</span>
                        </span>
                      </Link>
                    </td>
                    <td data-label={t('drains.apps')} className="[overflow-wrap:anywhere]">{drainScope(t, drain, data.places)}</td>
                    <td data-label={t('ui.state')}>
                      <div>
                        <StatusBadge tone={state.tone} label={t(state.label)} />
                        {problem ? <p className="mt-1 max-w-[44ch] text-xs text-err [overflow-wrap:anywhere]">{drainReason(t, locale, apiError, problem)}</p> : null}
                      </div>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </LayerCard>
      ) : (
        <ResourceEmpty framed icon={<Send />} title={t('drains.empty')} description={t('drains.emptyHint')} actionLabel={canChange ? t('outside.add') : undefined} onAction={() => setAdding(true)} />
      )}
      <Dialog open={adding || !!key} onOpenChange={(open) => { if (!open) close() }}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          {key ? <SigningKey value={key} onClose={close} /> : adding && data ? <DrainForm places={data.places} onClose={close} onAdded={(secret) => { if (secret) setKey(secret); else close(); void refresh() }} /> : null}
        </DialogContent>
      </Dialog>
    </section>
  )
}
