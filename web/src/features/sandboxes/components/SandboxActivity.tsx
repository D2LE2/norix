import { useCallback, useState } from 'react'
import { History } from 'lucide-react'
import type { SandboxDestination, SandboxEvent } from '../../../gen/v1/sandbox_pb'
import { useLocale, type TFn } from '../../../shared/i18n'
import { relativeAge } from '../../../shared/lib/format'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { paginate, Pagination } from '../../../shared/ui/Pagination'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { Options } from '../../outside/components/parts'
import { eventText } from '../lib/sandbox'
import { listDestinations, listEvents } from '../services/sandboxes-api'

type Data = { events: SandboxEvent[]; destinations: SandboxDestination[]; days: number }
type Line = { key: string; at: number; text: string; allowed?: boolean }

function wentTo(t: TFn, { to, port, allowed, attempts }: SandboxDestination) {
  const place = to === 'others' ? t('sandboxes.activity.others') : port ? `${to}:${port}` : to
  const text = t(allowed ? 'sandboxes.activity.went' : 'sandboxes.activity.tried', { to: place })
  return attempts > 1n ? `${text} · ${t('sandboxes.activity.times', { n: String(attempts) })}` : text
}

/** What happened to it and where it went (#451). Norix does not keep what is written in the terminal. */
export function SandboxActivity({ id, recorded }: { id: string; recorded: boolean }) {
  const { t, apiError } = useLocale()
  const [data, setData] = useState<Data | null>(null)
  const [error, setError] = useState('')
  const [show, setShow] = useState('all')
  const [page, setPage] = useState(0)
  const [pageSize, setPageSize] = useState(25)

  const refresh = useCallback(async () => {
    try {
      const [{ events, days }, destinations] = await Promise.all([listEvents(id), listDestinations(id)])
      setData({ events, days, destinations })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError, id])
  useRefresh(refresh, 10_000)

  const internet = show === 'internet'
  const lines: Line[] = !data ? [] : [
    ...(internet ? [] : data.events.map((event) => ({ key: String(event.id), at: Number(event.createdAt), text: eventText(t, apiError, event) }))),
    ...data.destinations.map((place) => ({ key: `${place.to} ${place.port} ${place.allowed}`, at: Number(place.lastAt), text: wentTo(t, place), allowed: place.allowed })),
  ].sort((a, b) => b.at - a.at)

  return (
    <>
      <Options name="activity" title={t('sandboxes.activity.show')} value={show} onChange={(next) => { setShow(next); setPage(0) }} options={[{ value: 'all', label: t('sandboxes.activity.all') }, { value: 'internet', label: t('sandboxes.activity.internet') }]} />
      {error ? <ErrorState what={t('sandboxes.activity')} message={error} onRetry={() => void refresh()} /> : null}
      {!data ? (
        error ? null : <LoadingRows rows={5} columns={3} />
      ) : lines.length ? (
        <LayerCard flush aria-label={t('sandboxes.activity')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('sandboxes.activity.what')}</th>
                <th scope="col">{t('sandboxes.activity.result')}</th>
                <th scope="col">{t('sandboxes.activity.when')}</th>
              </tr>
            </thead>
            <tbody>
              {paginate(lines, page, pageSize).map((line) => {
                const at = new Date(line.at * 1000)
                return (
                  <tr key={line.key}>
                    <td className="nx-cell-primary"><span className="[overflow-wrap:anywhere]">{line.text}</span></td>
                    <td data-label={line.allowed === undefined ? undefined : t('sandboxes.activity.result')}>{line.allowed === undefined ? null : <StatusBadge tone={line.allowed ? 'ok' : 'warn'} label={t(line.allowed ? 'sandboxes.activity.allowed' : 'sandboxes.activity.closed')} />}</td>
                    <td data-label={t('sandboxes.activity.when')}><time dateTime={at.toISOString()} title={at.toLocaleString()}>{relativeAge(t, at.toISOString())}</time></td>
                  </tr>
                )
              })}
            </tbody>
          </table>
          <Pagination page={page} pageSize={pageSize} total={lines.length} onPageChange={setPage} onPageSizeChange={(size) => { setPageSize(size); setPage(0) }} />
        </LayerCard>
      ) : (
        <ResourceEmpty framed icon={<History />} title={t(internet ? 'sandboxes.activity.noneNet' : 'sandboxes.activity.none')} description={t('sandboxes.activity.noneHint')} />
      )}
      {data ? <p className="max-w-[70ch] text-sm text-fg-dim">{t(recorded ? 'sandboxes.activity.days' : 'sandboxes.activity.stays', { n: data.days })}</p> : null}
    </>
  )
}
