import { useEffect, useState, type FormEvent } from 'react'
import { Server } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { Node } from '../../../gen/v1/agent_pb'
import type { ManagedDatabase, ManagedDatabaseApp, ManagedDatabaseReplica } from '../../../gen/v1/database_pb'
import { useLocale } from '../../../shared/i18n'
import { changes } from '../../../shared/lib/changes'
import { nodeCanRunContainers, relativeAge } from '../../../shared/lib/format'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { dbStatus, timeLabel } from '../lib/database-display'
import { hasData, isSwitching, liveReplica, replicaState } from '../lib/replica'
import { addManagedDatabaseReplica, listManagedDatabaseApps, promoteManagedDatabaseReplica, removeManagedDatabaseReplica } from '../services/databases-api'

type Props = {
  database: ManagedDatabase
  replicas: ManagedDatabaseReplica[]
  nodes: Node[]
  nodeName: string
  /** The node of the database does not answer. */
  lost: boolean
  canChange: boolean
  refresh: () => Promise<void>
  onPromote: () => void
}

/** A second copy of a PostgreSQL database on another node (#738). */
export function DatabaseReplica({ database, replicas, nodes, nodeName, lost, canChange, refresh, onPromote }: Props) {
  const { t, locale, apiError } = useLocale()
  const [adding, setAdding] = useState('')
  const [removing, setRemoving] = useState<ManagedDatabaseReplica | null>(null)
  const replica = liveReplica(replicas)
  const free = nodes
    .filter((node) => node.id !== database.nodeId && !node.draining && !node.cordoned && nodeCanRunContainers(node))
    .sort((a, b) => Number(b.diskFreeMb - a.diskFreeMb))
  const answers = (id: string) => nodes.find((node) => node.id === id)?.status === 'online'
  const canAdd = canChange && !replica && dbStatus(database) === 'ready' && !lost

  function situation(item: ManagedDatabaseReplica) {
    const until = relativeAge(t, new Date(Number(item.safeUntil) * 1000).toISOString())
    if (item.status === 'stopping_primary') return t('databases.replica.stopping', { node: nodeName })
    if (item.status === 'promoting') return t('databases.replica.promoting', { node: item.nodeName })
    if (item.status === 'removing') return t('databases.replica.removing', { node: item.nodeName })
    if (item.status === 'creating') return t('databases.replica.copying', { name: database.name })
    if (lost) return t('databases.replica.hasUntil', { when: timeLabel(item.safeUntil, locale) })
    const has = t('databases.replica.hasUntil', { when: until })
    if (item.status === 'failed') return has
    if (!item.connected) return `${has} ${t(answers(item.nodeId) ? 'databases.replica.apart' : 'databases.replica.silent', { node: item.nodeName, main: nodeName })}`
    return has
  }

  return (
    <>
      {replica ? (
        <LayerCard title={t('databases.replica')} description={t('databases.replica.hint')}>
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <h3 className="min-w-0 text-base font-[650] [overflow-wrap:anywhere]">{replica.nodeName}</h3>
            <StatusBadge live {...stateOf(replica)} />
          </div>
          <p className="mt-2 max-w-[70ch] text-sm text-fg-dim">{situation(replica)}</p>
          {replica.lastError ? <p className="mt-2 max-w-[70ch] text-sm text-err [overflow-wrap:anywhere]">{apiError(replica.lastError)}</p> : null}
          {replica.switchError ? (
            <p role="alert" className="mt-4 max-w-[70ch] text-sm text-err [overflow-wrap:anywhere]">{t('databases.replica.switchFailed', { reason: apiError(replica.switchError) })}</p>
          ) : null}
          {canChange && replica.status !== 'removing' ? (
            <div className="mt-4 flex flex-wrap gap-2">
              {hasData(replica) && !lost ? <Button type="button" variant="outline" onClick={onPromote}>{t('databases.replica.promote')}</Button> : null}
              <Button type="button" variant="outline" onClick={() => setRemoving(replica)}>{t(isSwitching(replica) ? 'databases.replica.giveUp' : 'databases.replica.remove')}</Button>
            </div>
          ) : null}
        </LayerCard>
      ) : (
        <ResourceEmpty
          framed
          icon={<Server />}
          title={free.length || lost ? t('databases.replica.none', { name: database.name, node: nodeName }) : t('databases.replica.needsNode')}
          description={`${t('databases.replica.noneHint')} ${canChange ? '' : t('databases.replica.onlyAdmins')}`.trim()}
          actionLabel={!canChange || lost ? undefined : t(free.length ? 'databases.replica.add' : 'metrics.connect')}
          onAction={() => canAdd ? setAdding(free[0].id) : toast.error(t('databases.replica.notReady'))}
          actionHref={free.length ? undefined : '/nodes/new'}
        />
      )}

      {replicas.filter((item) => item.status === 'old_primary').map((old) => (
        <LayerCard key={old.id} title={t('databases.replica.before')}>
          <p className="max-w-[70ch] text-sm text-fg-dim [overflow-wrap:anywhere]">
            {t(old.stopped ? 'databases.replica.beforeStopped' : 'databases.replica.beforeWaiting', { node: old.nodeName, volume: old.volumeName })}
          </p>
          {old.lastError ? (
            <ul className="mt-2 flex max-w-[70ch] flex-col gap-1 text-sm text-warn-text [overflow-wrap:anywhere]">
              {old.lastError.split('; ').map((line) => <li key={line}>{apiError(line)}</li>)}
            </ul>
          ) : null}
          {canChange && old.stopped ? (
            <div className="mt-4 flex flex-wrap gap-2">
              {canAdd && free.some((node) => node.id === old.nodeId) ? <Button type="button" variant="outline" onClick={() => setAdding(old.nodeId)}>{t('databases.replica.addThere', { node: old.nodeName })}</Button> : null}
              <Button type="button" variant="outline" onClick={() => setRemoving(old)}>{t('databases.replica.forget')}</Button>
            </div>
          ) : null}
        </LayerCard>
      ))}

      <Dialog open={!!adding} onOpenChange={(open) => { if (!open) setAdding('') }}>
        <DialogContent>{adding ? <AddForm database={database} nodes={free} first={adding} refresh={refresh} onClose={() => setAdding('')} /> : null}</DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={!!removing}
        onOpenChange={(open) => { if (!open) setRemoving(null) }}
        {...(removing?.status === 'old_primary'
          ? { title: t('databases.replica.forgetTitle'), description: t('databases.replica.forgetBody', { node: removing.nodeName, volume: removing.volumeName }), actionLabel: t('databases.replica.forget'), success: t('databases.replica.forgotten') }
          : isSwitching(removing ?? undefined)
            ? { title: t('databases.replica.giveUpTitle'), description: t('databases.replica.giveUpBody', { name: database.name, node: nodeName, replica: removing?.nodeName ?? '' }), actionLabel: t('databases.replica.giveUp'), success: t('databases.replica.removed') }
            : { title: t('databases.replica.removeTitle'), description: t('databases.replica.removeBody', { name: database.name, node: nodeName, replica: removing?.nodeName ?? '' }), actionLabel: t('databases.replica.remove'), success: t('databases.replica.removed') })}
        onConfirm={() => removeManagedDatabaseReplica(database.id, removing?.id ?? '')}
        onDone={refresh}
      />
    </>
  )

  function stateOf(item: ManagedDatabaseReplica) {
    // Without its main one nothing arrives, and that is not a problem of the replica.
    const state = lost && hasData(item) ? { status: 'ready', label: 'databases.replica.state.waiting' as const } : replicaState(item)
    return { status: state.status, label: t(state.label) }
  }
}

function AddForm({ database, nodes, first, refresh, onClose }: { database: ManagedDatabase; nodes: Node[]; first: string; refresh: () => Promise<void>; onClose: () => void }) {
  const { t, apiError } = useLocale()
  const [node, setNode] = useState(first)
  const [wrong, setWrong] = useState('')
  const [busy, setBusy] = useState(false)

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setWrong('')
    try {
      await addManagedDatabaseReplica(database.id, node)
    } catch (cause) {
      setWrong(apiError(cause))
      setBusy(false)
      return
    }
    changes.emit()
    await refresh()
    onClose()
  }

  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void onSubmit(event)}>
      <DialogHeader>
        <DialogTitle>{t('databases.replica.addTitle', { name: database.name })}</DialogTitle>
        <DialogDescription>{t('databases.replica.addHint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('databases.replica.where')}>
        {(field) => <FormSelect id={field.id} className="w-full" value={node} onValueChange={setNode} options={nodes.map((item) => ({ value: item.id, label: item.name }))} />}
      </FormField>
      {wrong ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{wrong}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('databases.replica.add')}</Button>
      </DialogFooter>
    </form>
  )
}

/** Asks before the replica takes the place of the main one. With both nodes working nothing is lost. */
export function PromoteReplica({ database, replica, nodeName, lost, open, onOpenChange, refresh }: {
  database: ManagedDatabase
  replica: ManagedDatabaseReplica
  nodeName: string
  lost: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
  refresh: () => Promise<void>
}) {
  const { t, locale } = useLocale()
  const since = timeLabel(replica.safeUntil, locale)
  const [sure, setSure] = useState(false)
  const change = (next: boolean) => {
    setSure(false)
    onOpenChange(next)
  }
  const done = () => {
    changes.emit()
    return refresh()
  }
  const names = { node: replica.nodeName, main: nodeName, name: database.name, when: since }

  if (!lost && replica.connected && replica.status === 'ready') {
    return (
      <Dialog open={open} onOpenChange={change}>
        <DialogContent>{open ? <SafeForm database={database} replica={replica} nodeName={nodeName} done={done} onClose={() => change(false)} /> : null}</DialogContent>
      </Dialog>
    )
  }
  return (
    <ConfirmDestructiveDialog
      open={open}
      onOpenChange={change}
      title={t(lost ? 'databases.replica.lostTitle' : 'databases.replica.apartTitle', names)}
      description={t('databases.replica.lose', names)}
      confirmText={database.name}
      actionLabel={t('databases.replica.promoteAnyway')}
      ready={!lost || sure}
      onConfirm={() => promoteManagedDatabaseReplica(database.id, true)}
      success={t('databases.replica.going', names)}
      onDone={done}
    >
      {open ? <Followers database={database} main={nodeName} /> : null}
      {lost ? (
        <label className="flex items-start gap-3 text-sm">
          <input type="checkbox" className="mt-1 size-4 shrink-0 accent-primary" checked={sure} onChange={(event) => setSure(event.target.checked)} />
          <span>
            <strong className="block font-[650] text-fg">{t('databases.replica.sure', names)}</strong>
            <span className="text-fg-dim">{t('databases.replica.sureHint')}</span>
          </span>
        </label>
      ) : null}
    </ConfirmDestructiveDialog>
  )
}

function SafeForm({ database, replica, nodeName, done, onClose }: { database: ManagedDatabase; replica: ManagedDatabaseReplica; nodeName: string; done: () => Promise<void>; onClose: () => void }) {
  const { t, apiError } = useLocale()
  const [busy, setBusy] = useState(false)
  const [wrong, setWrong] = useState('')

  async function go() {
    setBusy(true)
    setWrong('')
    try {
      await promoteManagedDatabaseReplica(database.id, false)
    } catch (cause) {
      setWrong(apiError(cause))
      setBusy(false)
      return
    }
    await done()
    onClose()
  }

  return (
    <div className="flex flex-col gap-6">
      <DialogHeader>
        <DialogTitle>{t('databases.replica.moveTitle', { name: database.name, node: replica.nodeName })}</DialogTitle>
        <DialogDescription>{t('databases.replica.moveHint')}</DialogDescription>
      </DialogHeader>
      <Followers database={database} main={nodeName} />
      {wrong ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{wrong}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="button" disabled={busy} onClick={() => void go()}>{t('databases.replica.moveGo', { node: replica.nodeName })}</Button>
      </DialogFooter>
    </div>
  )
}

/** The apps that go with the database, and the ones that cannot. */
function Followers({ database, main }: { database: ManagedDatabase; main: string }) {
  const { t, apiError } = useLocale()
  const [apps, setApps] = useState<ManagedDatabaseApp[] | null>(null)
  const [wrong, setWrong] = useState('')
  useEffect(() => {
    void listManagedDatabaseApps(database.id).then(setApps, (cause) => setWrong(apiError(cause)))
  }, [database.id, apiError])
  const list = (stays: boolean) => apps?.filter((app) => app.stays === stays).map((app) => app.name).join(', ')
  const move = list(false), stay = list(true)
  if (wrong) return <p className="text-sm text-err [overflow-wrap:anywhere]">{wrong}</p>
  if (!apps) return <p className="text-sm text-fg-dim" role="status">{t('ui.loading')}</p>
  return (
    <div className="flex flex-col gap-2 text-sm [overflow-wrap:anywhere]">
      <p>{move ? t('databases.replica.appsMove', { apps: move }) : t('databases.replica.appsNone')}</p>
      {stay ? <p className="text-warn-text">{t('databases.replica.appsStay', { apps: stay, node: main })}</p> : null}
    </div>
  )
}
