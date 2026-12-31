import { useCallback, useState } from 'react'
import { Send } from 'lucide-react'
import { useNavigate, useParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Role } from '../../../gen/v1/auth_pb'
import type { LogDrain } from '../../../gen/v1/metrics_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { sessionStore } from '../../auth/services/session'
import { drainReason, drainScope, drainState, failingNodes, waitingBytes, waitingSize } from '../lib/drain'
import { deleteDrain, listDrains, listPlaces, setDrainEnabled, type Place } from '../services/outside-api'
import { Back } from './parts'

const REFRESH_MS = 5000
const LIST = '/observability/outside'

/** One destination: what each node sent, what waits and what was lost (#481). */
export function DrainPage() {
  const { drainId = '' } = useParams()
  const { t, locale, apiError } = useLocale()
  const navigate = useNavigate()
  const [data, setData] = useState<{ drain?: LogDrain; places: Place[] } | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState<'stop' | 'delete' | ''>('')
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  const refresh = useCallback(async () => {
    try {
      const [drains, places] = await Promise.all([listDrains(), listPlaces()])
      setData({ drain: drains.find((item) => item.id === drainId), places })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [drainId, apiError])
  useRefresh(refresh, REFRESH_MS)

  const drain = data?.drain
  if (!drain) {
    return (
      <section className="flex flex-col gap-6">
        <Back to={LIST} label={t('drains.title')} />
        <h1 className="sr-only">{t('outside.destination')}</h1>
        {error ? <ErrorState what={t('outside.destination')} message={error} onRetry={() => void refresh()} /> : null}
        {data ? <ResourceEmpty framed icon={<Send />} title={t('drains.missing')} description={t('drains.missingHint')} actionLabel={t('drains.see')} actionHref={LIST} /> : error ? null : <LoadingRows rows={3} columns={3} />}
      </section>
    )
  }

  const state = drainState(drain)
  const waiting = waitingBytes(drain.nodes)
  const problem = failingNodes(drain)[0]
  const count = (value: bigint) => (value > 0n ? Number(value).toLocaleString(locale) : t('drains.nothing'))

  async function toggle() {
    if (!drain) return
    if (drain.enabled && waiting > 0) return setAsking('stop')
    setBusy(true)
    try {
      await setDrainEnabled(drain, !drain.enabled)
      toast.success(t(drain.enabled ? 'outside.stopped' : 'outside.started', { name: drain.name }))
      await refresh()
    } catch (cause) {
      toast.error(apiError(cause))
    }
    setBusy(false)
  }

  return (
    <section className="flex flex-col gap-6">
      <Back to={LIST} label={t('drains.title')} />
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h1 className="nx-title [overflow-wrap:anywhere]">{drain.name}</h1>
          <div className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-fg-dim">
            <StatusBadge live tone={state.tone} label={t(state.label)} />
            <span className="[overflow-wrap:anywhere]">{t(`outside.kind.${drain.kind}` as MessageKey)} · {drain.target}</span>
          </div>
        </div>
        {canChange ? (
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="outline" disabled={busy} onClick={() => void toggle()}>{t(drain.enabled ? 'outside.stop' : 'outside.start')}</Button>
            <Button type="button" variant="destructive" disabled={busy} onClick={() => setAsking('delete')}>{t('outside.delete')}</Button>
          </div>
        ) : null}
      </header>
      {error ? <ErrorState what={t('outside.destination')} message={error} onRetry={() => void refresh()} /> : null}
      {problem ? (
        <section role="alert" className="rounded-2xl bg-err-wash px-(--nx-pad) py-4 text-sm">
          <h2 className="mb-1 text-base font-[650]">{t('drains.failing')}</h2>
          <p className="max-w-[70ch] text-fg-dim [overflow-wrap:anywhere]">{t('drains.failingBody', { reason: drainReason(t, locale, apiError, problem) })}</p>
        </section>
      ) : null}
      {drain.nodes.length ? (
        <LayerCard flush title={t('drains.nodes')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('ui.node')}</th>
                <th scope="col">{t('drains.sent')}</th>
                <th scope="col">{t('drains.waiting')}</th>
                <th scope="col">{t('drains.lost')}</th>
              </tr>
            </thead>
            <tbody>
              {drain.nodes.map((node) => (
                <tr key={node.nodeId}>
                  <td className="nx-cell-primary">
                    <div className="min-w-0 [overflow-wrap:anywhere]">
                      {node.nodeName}
                      {drain.enabled && node.lastError ? <span className="mt-1 block max-w-[44ch] text-xs font-normal text-err">{apiError(node.lastError)}</span> : null}
                    </div>
                  </td>
                  <td data-label={t('drains.sent')} className="tabular-nums">{count(node.sent)}</td>
                  <td data-label={t('drains.waiting')} className="tabular-nums">{node.waitingBytes > 0n ? waitingSize(t, locale, Number(node.waitingBytes)) : t('drains.nothing')}</td>
                  <td data-label={t('drains.lost')} className="tabular-nums">{count(node.dropped)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </LayerCard>
      ) : drain.enabled ? (
        <LayerCard title={t('drains.nodes')}><p className="max-w-[70ch] text-sm text-fg-dim">{t(drain.logs || drain.metrics ? 'drains.noNodes' : 'drains.tracesOnly')}</p></LayerCard>
      ) : null}
      <LayerCard title={t('drains.sends')}>
        <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-2">
          <div><dt className="text-fg-dim">{t('drains.data')}</dt><dd>{(['logs', 'metrics', 'traces'] as const).filter((item) => drain[item]).map((item) => t(`drains.${item}`)).join(', ')}</dd></div>
          <div className="min-w-0"><dt className="text-fg-dim">{t('drains.apps')}</dt><dd className="[overflow-wrap:anywhere]">{drainScope(t, drain, data.places)}</dd></div>
        </dl>
        {drain.traces ? <p className="mt-4 max-w-[70ch] text-sm text-fg-dim">{t('drains.tracesHint')}</p> : null}
      </LayerCard>

      <ConfirmDestructiveDialog
        open={asking === 'stop'}
        onOpenChange={() => setAsking('')}
        title={t('drains.stopTitle', { name: drain.name })}
        description={t('drains.stopBody', { size: waitingSize(t, locale, waiting) })}
        actionLabel={t('outside.stop')}
        onConfirm={() => setDrainEnabled(drain, false)}
        success={t('outside.stopped', { name: drain.name })}
        onDone={refresh}
      />
      <ConfirmDestructiveDialog
        open={asking === 'delete'}
        onOpenChange={() => setAsking('')}
        title={t('outside.deleteTitle', { name: drain.name })}
        description={t('drains.deleteBody')}
        actionLabel={t('outside.delete')}
        onConfirm={() => deleteDrain(drain.id)}
        success={t('outside.deleted', { name: drain.name })}
        onDone={() => navigate(LIST)}
      />
    </section>
  )
}
