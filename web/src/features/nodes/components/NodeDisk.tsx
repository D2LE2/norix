import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import type { ImageCleanup, Node } from '../../../gen/v1/agent_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { relativeAge } from '../../../shared/lib/format'
import { MIB, size, sizeParts } from '../../../shared/lib/size'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { canClean, diskFree, diskLevel, diskTotal } from '../lib/disk'
import { listCleanups, setAutomaticCleanup } from '../services/cleanup-api'
import { NodeUse } from './NodeTable'

/** What is free, what can fail and what to do; the use of the node beside it (#732). */
export function NodeSpace({ node, canChange }: { node: Node; canChange: boolean }) {
  const { t, locale } = useLocale()
  const level = diskLevel(node)
  const [value, unit] = sizeParts(locale, diskFree(node))
  // Measured, and nothing can go.
  const nothing = level !== 'ok' && node.diskUse?.removableMb === 0n
  return (
    <section aria-labelledby="node-space" className="grid items-center gap-8 lg:grid-cols-[minmax(0,1fr)_344px]">
      <div>
        <h2 id="node-space" className="text-base font-[650] text-fg">{t(level === 'ok' ? 'disk.fine' : level === 'warn' ? 'disk.low' : 'disk.urgent')}</h2>
        <p className="mt-2 mb-2 text-5xl font-[650] tracking-tight text-fg">
          {value}<span className="ml-2 text-xl tracking-normal">{t('disk.freeOf', { unit, total: size(locale, diskTotal(node)) })}</span>
        </p>
        <p className="max-w-[48ch] text-base text-fg-dim">{t(level === 'ok' ? 'disk.fineHint' : nothing ? 'disk.nothingToClean' : 'disk.lowHint')}</p>
        {level !== 'ok' && !nothing && canChange && canClean(node) ? (
          <Button asChild size="lg" className="mt-6"><Link to={`/nodes/${node.id}/clean`}>{t('disk.see')}</Link></Button>
        ) : null}
      </div>
      <div className="nx-card"><div className="nx-well"><NodeUse node={node} wide /></div></div>
    </section>
  )
}

/** What fills the disk, and the automatic cleanup. */
export function DiskCard({ node, canChange, onChanged }: { node: Node; canChange: boolean; onChanged: () => Promise<void> }) {
  const { t, apiError, locale } = useLocale()
  const [cleanups, setCleanups] = useState<ImageCleanup[]>([])
  const [busy, setBusy] = useState(false)
  const clean = canClean(node)

  useEffect(() => {
    if (!clean) return
    // It is one line of the page: without it, the rest is still true.
    listCleanups(node.id).then(setCleanups, () => {})
  }, [clean, node.id])

  const total = diskTotal(node), free = diskFree(node), used = total - free
  const use = node.diskUse
  const data = Number(use?.dataMb ?? 0), images = Number(use?.imagesMb ?? 0), removable = Number(use?.removableMb ?? 0)
  const parts: [MessageKey, number, string][] = use
    ? [['disk.part.data', data, 'var(--nx-info)'], ['disk.part.images', images, 'var(--nx-ok)'], ['disk.part.removable', removable, 'var(--nx-warn)'], ['disk.part.rest', Math.max(0, used - data - images - removable), 'var(--nx-idle)']]
    : [['disk.part.used', used, 'var(--nx-idle)']]
  const last = cleanups.find((item) => !item.listOnly && item.status === 'done')

  async function toggle() {
    setBusy(true)
    try {
      await setAutomaticCleanup(node.id, !node.automaticImageCleanup)
      toast.success(t(node.automaticImageCleanup ? 'disk.autoOff' : 'disk.autoOn'))
      await onChanged()
    } catch (cause) {
      toast.error(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  return (
    <LayerCard title={t('ui.disk')}>
      <div className="flex h-4 gap-px overflow-hidden rounded-lg bg-[var(--nx-divider)]" aria-hidden>
        {parts.map(([name, mb, color]) => (mb > 0 ? <span key={name} className="min-w-1" style={{ width: `${(mb / total) * 100}%`, background: color }} /> : null))}
      </div>
      <dl className="mt-4 grid gap-x-8 gap-y-2 text-sm sm:grid-cols-2 xl:grid-cols-3">
        {[...parts, ['disk.part.free', free, 'var(--nx-divider)'] as const].map(([name, mb, color]) => (
          <div key={name} className="flex items-center gap-2">
            <span className="size-3 shrink-0 rounded" style={{ background: color }} aria-hidden />
            <dt className="min-w-0 flex-1 text-fg-dim">{t(name)}</dt>
            <dd className="shrink-0 font-[550] text-fg tabular-nums">{size(locale, mb)}</dd>
          </div>
        ))}
      </dl>
      {clean ? (
        <div className="mt-6 flex flex-wrap items-center justify-between gap-4 border-t border-[var(--nx-divider)] pt-6">
          <div className="min-w-0 flex-1 basis-72 text-sm text-fg-dim">
            <p className="font-[550] text-fg">{t(node.automaticImageCleanup ? 'disk.isOn' : 'disk.isOff')}</p>
            <p>{t(node.automaticImageCleanup ? 'disk.isOnHint' : 'disk.isOffHint')}</p>
            <p>{last ? t('disk.last', { when: relativeAge(t, last.finishedAt), size: size(locale, Number(last.freedBytes) / MIB) }) : t('disk.never')}</p>
          </div>
          {canChange ? (
            <div className="flex flex-wrap gap-2">
              <Button asChild variant="outline"><Link to={`/nodes/${node.id}/clean`}>{t('disk.clean')}</Link></Button>
              <Button type="button" variant="outline" disabled={busy} onClick={() => void toggle()}>{t(node.automaticImageCleanup ? 'disk.turnOff' : 'disk.turnOn')}</Button>
            </div>
          ) : null}
        </div>
      ) : null}
    </LayerCard>
  )
}
