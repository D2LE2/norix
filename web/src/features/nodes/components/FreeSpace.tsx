import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import type { ImageCleanup, Node, NodeImage } from '../../../gen/v1/agent_pb'
import { useLocale } from '../../../shared/i18n'
import { changes } from '../../../shared/lib/changes'
import { relativeAge } from '../../../shared/lib/format'
import { MIB, size } from '../../../shared/lib/size'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { canClean, diskFree, diskLevel } from '../lib/disk'
import { getCleanup, listCleanups, startCleanup } from '../services/cleanup-api'

const LOOK_MS = 2000

/** The exact list of what goes, and one button (#732). There is no second question: the list is in view. */
export function FreeSpace({ node, canChange, onChanged }: { node: Node; canChange: boolean; onChanged: () => Promise<void> }) {
  const { t, apiError, locale } = useLocale()
  const [current, setCurrent] = useState<ImageCleanup | null>(null)
  const [last, setLast] = useState<ImageCleanup | undefined>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const possible = canClean(node) && node.status === 'online'

  const ask = useCallback(async () => {
    setError('')
    setCurrent(null)
    try {
      const before = await listCleanups(node.id)
      setLast(before.find((item) => !item.listOnly && item.status === 'done'))
      // One that has not ended does not let another one start.
      if (canChange && possible) setCurrent(before.find((item) => item.status === 'pending') ?? (await startCleanup(node.id)))
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [node.id, canChange, possible, apiError])

  const asked = useRef(false)
  useEffect(() => {
    if (asked.current) return
    asked.current = true
    void ask()
  }, [ask])

  const waiting = current?.status === 'pending' ? current.id : ''
  useEffect(() => {
    if (!waiting) return
    const timer = window.setInterval(() => {
      getCleanup(waiting).then((next) => {
        if (next.status === 'pending') return
        setCurrent(next)
        changes.emit()
        void onChanged()
      }, (cause) => setError(apiError(cause)))
    }, LOOK_MS)
    return () => window.clearInterval(timer)
  }, [waiting, onChanged, apiError])

  async function remove(list: ImageCleanup) {
    setBusy(true)
    setError('')
    try {
      setCurrent(await startCleanup(node.id, list.id))
      changes.emit()
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  const mb = (image: NodeImage) => Number(image.freesBytes || image.sizeBytes) / MIB
  const images = current?.images ?? []
  // The node measures it with the parts that the images share, and with the cache of the builds.
  const total = Math.max(images.reduce((sum, image) => sum + Number(image.freesBytes) / MIB, 0), Number(node.diskUse?.removableMb ?? 0)) || images.reduce((sum, image) => sum + mb(image), 0)
  const listed = current?.listOnly && current.status === 'done'
  const stayed = images.filter((image) => !image.removed)

  return (
    <>
      <header className="flex flex-col gap-2">
        <h2 className="nx-title">{t('disk.clean')}</h2>
        <p className="text-sm text-fg-dim">{t('disk.freeNow', { name: node.name, size: size(locale, diskFree(node)) })}</p>
      </header>
      {error || current?.error ? <ErrorState what={t('disk.theList')} message={error || apiError(current?.error)} onRetry={() => void ask()} /> : null}
      {!canChange ? (
        <p className="text-sm">{t('disk.onlyAdmins')}</p>
      ) : !possible ? (
        <p className="text-sm">{t('disk.notHere')}</p>
      ) : error || current?.error ? null : !current || current.status === 'pending' ? (
        <LayerCard title={t(current && !current.listOnly ? 'disk.removing' : 'disk.asking')} description={t(current && !current.listOnly ? 'disk.removingHint' : 'disk.askingHint')}>
          <LoadingRows rows={3} columns={2} />
        </LayerCard>
      ) : !listed ? (
        <LayerCard title={t('disk.freed', { size: size(locale, Number(current.freedBytes) / MIB) })} description={t('disk.freedHint')}>
          {stayed.length ? <><p className="mb-2 text-sm text-fg">{t('disk.stayed')}</p><Images images={stayed} mb={mb} /></> : null}
          <Button asChild variant="outline" className={stayed.length ? 'mt-4' : ''}><Link to={`/nodes/${node.id}`}>{t('nodes.new.open')}</Link></Button>
        </LayerCard>
      ) : images.length || Number(node.diskUse?.removableMb ?? 0) > 0 ? (
        <LayerCard title={t('disk.goes')} description={t('disk.goesHint')}>
          <Groups images={images} mb={mb} />
          <p className="mt-4 text-sm text-fg-dim">{t('disk.cache')}</p>
          <Button type="button" size="lg" className="mt-6" disabled={busy} onClick={() => void remove(current)}>{t('disk.remove', { size: size(locale, total) })}</Button>
        </LayerCard>
      ) : (
        <LayerCard title={t('disk.nothing')} description={t(diskLevel(node) === 'ok' ? 'disk.nothingHint' : 'disk.nothingToClean')}>
          <p className="text-sm text-fg-dim">{last ? t('disk.last', { when: relativeAge(t, last.finishedAt), size: size(locale, Number(last.freedBytes) / MIB) }) : t('disk.never')}</p>
        </LayerCard>
      )}
      <LayerCard title={t('disk.stays')}>
        <ul className="list-disc space-y-1 pl-6 text-sm text-fg-dim">
          {(['disk.stays.volumes', 'disk.stays.databases', 'disk.stays.versions', 'disk.stays.apps', 'disk.stays.others'] as const).map((key) => <li key={key}>{t(key)}</li>)}
        </ul>
      </LayerCard>
    </>
  )
}

function Groups({ images, mb }: { images: NodeImage[]; mb: (image: NodeImage) => number }) {
  const { t, locale } = useLocale()
  const groups = [...new Set(images.map((image) => image.appId))].map((app) => {
    const items = images.filter((image) => image.appId === app)
    return { app, items, name: items[0].appName }
  })
  return (
    <ul>
      {groups.map(({ app, items, name }) => (
        <li key={app} className="border-b border-[var(--nx-divider)] last:border-b-0">
          <details>
            <summary className="cursor-pointer py-3 text-sm">
              <strong className="font-[650] text-fg [overflow-wrap:anywhere]">{app ? t('disk.group.app', { name }) : t('disk.group.other')}</strong>
              <span className="float-right ml-4 text-fg tabular-nums">{size(locale, items.reduce((sum, image) => sum + mb(image), 0))}</span>
              <span className="block pl-4 text-fg-dim">{t(items.length === 1 ? 'disk.imageOne' : 'disk.images', { n: items.length })} {t(app ? 'disk.group.appWhy' : 'disk.group.otherWhy')}</span>
            </summary>
            <div className="pb-4 pl-4"><Images images={items} mb={mb} /></div>
          </details>
        </li>
      ))}
    </ul>
  )
}

function Images({ images, mb }: { images: NodeImage[]; mb: (image: NodeImage) => number }) {
  const { locale } = useLocale()
  return (
    <ul className="text-xs text-fg-dim">
      {images.map((image) => (
        <li key={image.name} className="flex flex-wrap justify-between gap-x-4 py-1">
          <span className="nx-mono min-w-0 [overflow-wrap:anywhere]">{image.name}</span>
          <span className="shrink-0 tabular-nums">{size(locale, mb(image))}</span>
        </li>
      ))}
    </ul>
  )
}
