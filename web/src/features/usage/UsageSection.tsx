import { useCallback, useState, type FormEvent, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { ManagedDatabase } from '../../gen/v1/database_pb'
import type { Workload } from '../../gen/v1/workload_pb'
import { useLocale } from '../../shared/i18n'
import '../../shared/i18n/usage'
import { changes } from '../../shared/lib/changes'
import { useRefresh } from '../../shared/lib/useRefresh'
import { FormField } from '../../shared/ui/Form'
import { FormSelect } from '../../shared/ui/FormSelect'
import { ErrorState, LoadingRows } from '../../shared/ui/States'
import { UsageChart } from '../../shared/ui/UsageChart'
import { opsFetch } from '../ops/services/ops-api'
import { DatabaseMemory } from '../databases/components/DatabaseMemory'
import { deployApp, patchApp } from '../projects/services/app-page-api'
import { bytes, cpuScale, megabytes, memoryLow, nextSizes, percent, type Usage } from './lib'

const REFRESH_MS = 30_000
const HOUR = 3600

/** What an app or a database used during the last hour (#820). */
export function UsageSection({ path, replicas = 1, quiet, app, database, compose = false, mayChange = false, canDeploy = false, onChanged, onUsage }: {
  /** The address of its data. */
  path: string
  replicas?: number
  /** Why there is nothing to show: it does not run. */
  quiet?: 'usage.stopped' | 'usage.asleep'
  /** To give it more memory. */
  app?: Workload
  database?: ManagedDatabase
  compose?: boolean
  mayChange?: boolean
  canDeploy?: boolean
  onChanged?: () => void
  /** For a page that shows more of the same data. */
  onUsage?: (usage: Usage) => void
}) {
  const { t, locale, apiError } = useLocale()
  const [found, setFound] = useState<{ usage: Usage; at: number } | null>(null)
  const [error, setError] = useState('')
  const [raising, setRaising] = useState(false)

  const refresh = useCallback(async () => {
    try {
      const usage = await opsFetch<Usage>(path)
      setFound({ usage, at: Math.floor(Date.now() / 1000) })
      onUsage?.(usage)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [path, apiError, onUsage])
  useRefresh(refresh, REFRESH_MS)

  const usage = found?.usage
  const now = usage?.now
  const low = !quiet && !!now && memoryLow(now.memory, now.memory_limit)
  const old = usage?.old_node ? (
    <p className="text-sm text-fg-dim">
      {t('usage.old', { node: usage.old_node.name })} <Link className="underline underline-offset-4" to={`/nodes/${usage.old_node.id}`}>{t('usage.seeNode', { node: usage.old_node.name })}</Link>
    </p>
  ) : null

  let body: ReactNode
  if (quiet) body = <p className="text-sm text-fg-dim">{t(quiet)}</p>
  else if (error) body = <ErrorState what={t('usage.title')} message={error} onRetry={() => void refresh()} />
  else if (!usage) body = <LoadingRows rows={2} />
  else if (!usage.points.length) body = old ?? <p className="text-sm text-fg-dim">{t('usage.new')}</p>
  else body = (
    <>
      <Charts usage={usage} at={found.at} compose={compose} />
      {database && now && !database.memoryLimitMb ? (
        <div className="flex flex-wrap items-center justify-between gap-4">
          <p className="min-w-0 flex-1 basis-64 text-sm text-fg-dim">{t('usage.databaseFree', { node: now.memory_node })}</p>
          {mayChange ? <Button type="button" variant="outline" onClick={() => setRaising(true)}>{t('usage.setLimit')}</Button> : null}
        </div>
      ) : null}
      {old}
    </>
  )

  return (
    <section aria-label={t('usage.title')}>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="nx-card-title">{t('usage.title')}</h2>
          <p className="text-sm text-fg-dim">{compose ? t('usage.composePeriod') : replicas > 1 ? t('usage.replicas', { n: replicas }) : t('usage.period')}</p>
        </div>
        <Button asChild variant="outline"><Link to="/observability">{t('usage.compare')}</Link></Button>
      </div>
      {low ? (
        <div role="status" className="mb-4 flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-[var(--nx-card-border)] bg-well px-(--nx-pad) py-4 text-sm">
          <div className="min-w-0 flex-1 basis-64">
            <h3 className="text-base font-[650] text-warn-text">{t('usage.low')}</h3>
            <p className="text-fg-dim">{t('usage.lowText', { used: bytes(now.memory, locale), limit: bytes(now.memory_limit, locale) })}</p>
          </div>
          {(app || database) && mayChange ? <Button type="button" variant="outline" disabled={!!app && !canDeploy} onClick={() => setRaising(true)}>{t('usage.raise')}</Button> : null}
        </div>
      ) : null}
      {quiet ? null : usage?.services?.filter((service) => memoryLow(service.memory, service.memory_limit)).map((service) => (
        <div key={service.name} role="status" className="mb-4 rounded-2xl border border-[var(--nx-card-border)] bg-well px-(--nx-pad) py-4 text-sm">
          <h3 className="text-base font-[650] text-warn-text [overflow-wrap:anywhere]">{t('usage.serviceLow', { name: service.name })}</h3>
          <p className="text-fg-dim [overflow-wrap:anywhere]">{t('usage.serviceLowText', { used: bytes(service.memory, locale), limit: bytes(service.memory_limit, locale), name: service.name })}</p>
        </div>
      ))}
      <div className="nx-card">
        <div className="nx-well flex flex-col gap-6">{body}</div>
      </div>
      {database ? (
        <Dialog open={raising} onOpenChange={setRaising}>
          <DialogContent>
            {raising ? (
              <DatabaseMemory
                database={database}
                head={(used) => (
                  <DialogHeader>
                    <DialogTitle>{t(database.memoryLimitMb ? 'usage.memoryOf' : 'usage.limitTitle', { name: database.name })}</DialogTitle>
                    <DialogDescription>{used ? `${t('usage.limitNow', { used })} ` : ''}{t('usage.limitLive')}</DialogDescription>
                  </DialogHeader>
                )}
                onClose={() => setRaising(false)}
                onDone={() => { setRaising(false); onChanged?.() }}
              />
            ) : null}
          </DialogContent>
        </Dialog>
      ) : null}
      {app ? (
        <Dialog open={raising} onOpenChange={setRaising}>
          <DialogContent>{raising ? <RaiseMemory app={app} room={usage?.room ?? null} onClose={() => setRaising(false)} /> : null}</DialogContent>
        </Dialog>
      ) : null}
    </section>
  )
}

function Charts({ usage, at, compose }: { usage: Usage; at: number; compose: boolean }) {
  const { t, locale } = useLocale()
  const { now, points } = usage
  const cpuTop = cpuScale(usage.cpu_peak?.value ?? 0)
  // Without a measure now, the scale is the line itself.
  const limit = now?.memory_limit ?? 0
  const memoryTop = limit || now?.node_memory || usage.memory_peak?.value || 0
  const time = (seconds: number) => new Date(seconds * 1000).toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })
  const shared = { period: t('usage.period'), from: at - HOUR, to: at }
  return (
    <>
      <div className="grid gap-8 md:grid-cols-2">
        <UsageChart
          {...shared}
          label={t('ui.cpu')}
          value={now ? t('usage.of', { value: percent(now.cpu, locale), whole: now.cpu_node }) : t('usage.noData')}
          points={points.map((point) => ({ at: point.at, value: point.cpu }))}
          peak={usage.cpu_peak}
          max={cpuTop}
          cap={percent(cpuTop, locale)}
          format={(value) => percent(value, locale)}
          color="var(--chart-1)"
        />
        <UsageChart
          {...shared}
          label={t('ui.memory')}
          value={now ? (limit ? t('usage.of', { value: bytes(now.memory, locale), whole: bytes(limit, locale) }) : compose ? t('usage.of', { value: bytes(now.memory, locale), whole: bytes(now.node_memory, locale) }) : t('usage.noLimit', { value: bytes(now.memory, locale) })) : t('usage.noData')}
          points={points.map((point) => ({ at: point.at, value: point.memory }))}
          peak={usage.memory_peak}
          max={memoryTop}
          cap={limit ? t('usage.limit', { value: bytes(limit, locale) }) : now ? t('usage.allOf', { node: now.memory_node, value: bytes(memoryTop, locale) }) : bytes(memoryTop, locale)}
          format={(value) => bytes(value, locale)}
          color="var(--chart-2)"
        />
      </div>
      <details>
        <summary className="cursor-pointer text-sm underline underline-offset-4">{t('usage.table')}</summary>
        <div className="mt-4 max-h-80 overflow-auto" tabIndex={0} role="region" aria-label={t('usage.table')}>
          <table className="w-full text-left text-sm tabular-nums">
            <thead className="text-fg-dim">
              <tr>{[t('usage.time'), t('ui.cpu'), t('ui.memory')].map((name) => <th key={name} scope="col" className="py-2 pr-4 font-medium">{name}</th>)}</tr>
            </thead>
            <tbody className="divide-y divide-[var(--nx-divider)]">
              {points.toReversed().map((point) => (
                <tr key={point.at}>
                  <td className="py-2 pr-4">{time(point.at)}</td>
                  <td className="py-2 pr-4">{percent(point.cpu, locale)}</td>
                  <td className="py-2 pr-4">{bytes(point.memory, locale)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </>
  )
}

/** Saves the new limit and deploys the app, as its settings do. */
function RaiseMemory({ app, room, onClose }: { app: Workload; room: Usage['room']; onClose: () => void }) {
  const { t, locale, apiError } = useLocale()
  const now = Number(app.memoryLimitMb)
  const sizes = nextSizes(now)
  const [size, setSize] = useState(sizes[0])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      await deployApp(await patchApp(app, { memoryLimitMb: BigInt(size) }))
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
      return
    }
    toast.success(t('app.deploying', { name: app.name }))
    changes.emit()
    onClose()
  }

  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void onSubmit(event)}>
      <DialogHeader>
        <DialogTitle>{t('usage.raiseTitle', { name: app.name })}</DialogTitle>
        <DialogDescription>{t('usage.raiseNow', { limit: megabytes(now, locale) })}</DialogDescription>
      </DialogHeader>
      <FormField label={t('usage.raiseField')}>
        {(field) => <FormSelect id={field.id} className="w-full" value={String(size)} onValueChange={(value) => setSize(Number(value))} options={sizes.map((mb) => ({ value: String(mb), label: megabytes(mb, locale) }))} />}
      </FormField>
      {room ? <p className="text-sm text-fg-dim">{t('usage.room', { node: room.node, free: megabytes(room.free_mb, locale) })}</p> : null}
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('app.saveAndDeploy')}</Button>
      </DialogFooter>
    </form>
  )
}
