import '../../../shared/i18n/sandboxes'
import { lazy, Suspense, useCallback, useEffect, useState, type FormEvent } from 'react'
import { Boxes, FolderOpen, Globe, LayoutDashboard, Plug, SquareTerminal } from 'lucide-react'
import { Navigate, useNavigate, useParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { Role } from '../../../gen/v1/auth_pb'
import { SandboxState, type Sandbox, type SandboxAgent } from '../../../gen/v1/sandbox_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { CopyButton } from '../../../shared/ui/CopyButton'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import { SplitAction } from '../../../shared/ui/SplitAction'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { sessionStore } from '../../auth/services/session'
import type { ResourceChrome } from '../../dashboard/resource-chrome'
import { sizeLabel } from '../../databases/lib/database-display'
import { DURATIONS, EXAMPLES, stateOf, templateLabel, timeLeft } from '../lib/sandbox'
import { destroySandbox, extendSandbox, getSandbox, listAgents, startSandbox, stopSandbox } from '../services/sandboxes-api'
import { SandboxFiles } from './SandboxFiles'
import { SandboxNetwork } from './SandboxNetwork'
import { SandboxPorts } from './SandboxPorts'

const SandboxTerminal = lazy(() => import('./SandboxTerminal').then((m) => ({ default: m.SandboxTerminal })))
const SECTIONS = ['files', 'internet', 'ports', 'summary']

/** One sandbox: first its terminal, because that is what it is for (#415). */
export function SandboxDetailPage() {
  const { sandboxId = '', section = '' } = useParams()
  if (section && !SECTIONS.includes(section)) return <Navigate to={`/sandboxes/${sandboxId}`} replace />
  return <SandboxView key={sandboxId} id={sandboxId} section={section} />
}

function SandboxView({ id, section }: { id: string; section: string }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  /** `null`: it does not exist, or its time ended. */
  const [found, setFound] = useState<{ sandbox: Sandbox | null; portsAvailable: boolean } | undefined>()
  const [agents, setAgents] = useState<SandboxAgent[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [dialog, setDialog] = useState<'stop' | 'delete' | 'extend' | ''>('')
  const role = sessionStore.getUser()?.role
  const canUse = role === Role.OWNER || role === Role.ADMIN

  const refresh = useCallback(async () => {
    try {
      setFound(await getSandbox(id))
      setError('')
    } catch (cause) {
      const gone = cause instanceof Error && cause.message.startsWith('[not_found]')
      if (gone) setFound({ sandbox: null, portsAvailable: false })
      setError(gone ? '' : apiError(cause))
    }
  }, [apiError, id])
  useRefresh(refresh, 5000)
  useEffect(() => {
    // The page works without their names.
    listAgents().then(setAgents, () => undefined)
  }, [])

  const failure = error ? <ErrorState what={t('nav.sandboxes')} message={error} onRetry={() => void refresh()} /> : null
  const sandbox = found?.sandbox
  if (!sandbox) {
    return (
      <ResourceWorkspace chrome={null}>
        <h1 className="sr-only">{t('nav.sandboxes')}</h1>
        {failure ?? (found ? <ResourceEmpty framed icon={<Boxes />} title={t('sandboxes.missing')} description={t('sandboxes.missingDesc')} actionLabel={t('sandboxes.all')} actionHref="/sandboxes" /> : <LoadingRows rows={3} columns={2} />)}
      </ResourceWorkspace>
    )
  }

  const base = `/sandboxes/${sandbox.id}`
  const state = stateOf(sandbox.state)
  const running = sandbox.state === SandboxState.RUNNING
  const resting = [SandboxState.STOPPED, SandboxState.FAILED].includes(sandbox.state)
  const left = timeLeft(sandbox.expiresAt)
  const contains = sandbox.agent ? agents.find((agent) => agent.id === sandbox.agent)?.name ?? sandbox.agent : t(templateLabel(sandbox.template))
  const onNode = !!sandbox.nodeId
  // Of the others, a person who cannot use it only sees the summary.
  const usable = canUse && onNode
  const shown = usable ? section : 'summary'

  async function start() {
    setBusy(true)
    try {
      await startSandbox(id)
    } catch (cause) {
      toast.error(apiError(cause))
    }
    await refresh()
    setBusy(false)
  }

  const chrome: ResourceChrome = {
    id: sandbox.id,
    name: sandbox.name,
    kind: t('sandboxes.kind'),
    status: running ? 'running' : sandbox.state === SandboxState.FAILED ? 'failed' : sandbox.state === SandboxState.STOPPED ? 'stopped' : 'pending',
    statusLabel: t(state.label),
    crumbs: [{ label: t('nav.sandboxes'), to: '/sandboxes' }, { label: sandbox.name }],
    actions: !canUse ? undefined : onNode ? (
      <SplitAction
        label={t(resting ? 'sandboxes.start' : 'sandboxes.stop')}
        onClick={() => (resting ? void start() : setDialog('stop'))}
        busy={busy}
        disabled={!running && !resting}
        variant={resting ? 'default' : 'outline'}
        items={[
          { label: t('sandboxes.extend'), onSelect: () => setDialog('extend') },
          { label: t('common.delete'), onSelect: () => setDialog('delete'), destructive: true },
        ]}
      />
    ) : <Button type="button" size="sm" variant="outline" onClick={() => setDialog('delete')}>{t('common.delete')}</Button>,
    menu: {
      groups: [{
        items: usable ? [
          { to: base, label: t('sandboxes.terminal'), icon: SquareTerminal, end: true },
          { to: `${base}/files`, label: t('sandboxes.files'), icon: FolderOpen },
          { to: `${base}/internet`, label: t('sandboxes.internet'), icon: Globe },
          { to: `${base}/ports`, label: t('sandboxes.ports'), icon: Plug },
          { to: `${base}/summary`, label: t('sandboxes.summary'), icon: LayoutDashboard },
        ] : [{ to: base, label: t('sandboxes.summary'), icon: LayoutDashboard, end: true }],
      }],
    },
  }
  const isolation = sandbox.tier ? placeOf() : ''
  function placeOf() {
    const tier = t(`sandboxes.tier.${sandbox!.tier}` as MessageKey)
    return sandbox!.nodeName ? t('sandboxes.place', { tier, node: sandbox!.nodeName }) : t('sandboxes.placePanel', { tier })
  }
  const summary = [contains, isolation, `${sandbox.cpu} CPU`, `${sandbox.memoryMb} MB`, t(left.key, { n: left.n })].filter(Boolean).join(' · ')
  const changed = () => void refresh()

  return (
    <ResourceWorkspace chrome={chrome} summary={<span className="[overflow-wrap:anywhere]">{summary}</span>}>
      {failure}
      {sandbox.state === SandboxState.FAILED ? (
        <section role="alert" className="rounded-2xl bg-err-wash px-(--nx-pad) py-4 text-sm">
          <h2 className="mb-1 text-base font-[650]">{t('sandboxes.failedTitle')}</h2>
          <p className="max-w-[70ch] text-fg-dim [overflow-wrap:anywhere]">{apiError(sandbox.stateMessage).replace(/([^.])$/, '$1.')} {onNode ? t('sandboxes.failedHint') : ''}</p>
        </section>
      ) : sandbox.tier === 'container' ? (
        <section className="rounded-2xl border border-[var(--nx-card-border)] bg-well px-(--nx-pad) py-4 text-sm">
          <h2 className="mb-1 text-base font-[650] text-warn-text">{t('sandboxes.weakTitle')}</h2>
          <p className="max-w-[70ch] text-fg-dim">{t('sandboxes.weak')}.</p>
        </section>
      ) : null}
      {canUse && !onNode ? <p className="max-w-[70ch] text-sm text-fg-dim">{t('sandboxes.onlyCommands')}</p> : null}

      {shown === 'summary' ? (
        <Summary sandbox={sandbox} contains={contains} isolation={isolation} left={t(left.key, { n: left.n })} commands={canUse} />
      ) : !running ? (
        <ResourceEmpty framed icon={<Boxes />} title={t(resting ? 'sandboxes.closed' : 'sandboxes.waiting')} description={t(resting ? 'sandboxes.closedHint' : 'sandboxes.waitingHint')} />
      ) : shown === 'files' ? <SandboxFiles sandbox={sandbox} />
        : shown === 'internet' ? <SandboxNetwork key={String(sandbox.agentPending)} sandbox={sandbox} onChanged={changed} />
          : shown === 'ports' ? <SandboxPorts sandbox={sandbox} available={found.portsAvailable} onChanged={changed} />
            : <Suspense fallback={<Skeleton className="h-80 w-full" />}><SandboxTerminal sandbox={sandbox} onChanged={changed} /></Suspense>}

      <Dialog open={dialog === 'extend'} onOpenChange={() => setDialog('')}>
        <DialogContent>{dialog === 'extend' ? <ExtendForm sandbox={sandbox} onClose={() => setDialog('')} onDone={() => { setDialog(''); changed() }} /> : null}</DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={dialog === 'stop'}
        onOpenChange={() => setDialog('')}
        title={t('sandboxes.stopTitle', { name: sandbox.name })}
        description={t('sandboxes.stopBody')}
        actionLabel={t('sandboxes.stop')}
        onConfirm={() => stopSandbox(id)}
        success={t('sandboxes.stopped', { name: sandbox.name })}
        onDone={refresh}
      />
      <ConfirmDestructiveDialog
        open={dialog === 'delete'}
        onOpenChange={() => setDialog('')}
        title={t('destroy.sandboxTitle')}
        description={sandbox.agent ? t('sandboxes.deleteAgent') : t('destroy.sandboxBody', { name: sandbox.name })}
        actionLabel={t('common.delete')}
        onConfirm={() => destroySandbox(id)}
        success={t('destroy.sandbox', { name: sandbox.name })}
        onDone={() => {
          window.localStorage.removeItem(`norix-terminal-${id}`)
          navigate('/sandboxes')
        }}
      />
    </ResourceWorkspace>
  )
}

function Summary({ sandbox, contains, isolation, left, commands }: { sandbox: Sandbox; contains: string; isolation: string; left: string; commands: boolean }) {
  const { t } = useLocale()
  const allow = sandbox.egressAllow.length
  const idle = `sandboxes.idle.${sandbox.idleTimeoutSeconds}` as MessageKey
  const facts = [
    [t('sandboxes.starts'), contains],
    [t('sandboxes.isolation'), isolation || '—'],
    [t('sandboxes.memory'), `${sandbox.memoryMb} MB`],
    [t('sandboxes.cpus'), String(sandbox.cpu)],
    ...(sandbox.diskMb ? [[t('sandboxes.disk'), sizeLabel(sandbox.diskMb * 1024 * 1024)]] : []),
    [t('sandboxes.internet'), sandbox.egressMode === 'open' ? t('sandboxes.net.all') : allow === 1 ? t('sandboxes.addresses1') : allow ? t('sandboxes.addresses', { n: allow }) : t('sandboxes.net.none')],
    ...(sandbox.secretNames.length ? [[t('sandboxes.secretNames'), sandbox.secretNames.join(', ')]] : []),
    [t('sandboxes.idleAfter'), [0, 900, 3600].includes(sandbox.idleTimeoutSeconds) ? t(idle) : `${Math.round(sandbox.idleTimeoutSeconds / 60)} min`],
    [t('sandboxes.endsAlone'), left],
  ]
  const exec = `norix sandbox exec --id ${sandbox.id} -- ${EXAMPLES[sandbox.template] ?? EXAMPLES.blank}`
  const lines = sandbox.nodeId ? [`norix sandbox shell --id ${sandbox.id}`, `norix sandbox cp ./file.txt ${sandbox.id}:/root/`, exec] : [exec]
  return (
    <>
      <LayerCard title={t('sandboxes.about')}>
        <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-2">
          {facts.map(([label, value]) => (
            <div key={label} className="min-w-0"><dt className="text-fg-dim">{label}</dt><dd className="[overflow-wrap:anywhere]">{value}</dd></div>
          ))}
        </dl>
      </LayerCard>
      {commands ? (
        <LayerCard title={t('sandboxes.cli')} description={t('sandboxes.cliHint')}>
          <ul className="flex flex-col gap-2">
            {lines.map((line) => (
              <li key={line} className="flex items-start gap-2 rounded-lg bg-[var(--nx-sunk)] p-3">
                <code className="nx-mono min-w-0 flex-1 text-sm [overflow-wrap:anywhere]">{line}</code>
                <CopyButton value={line} label={t('sandboxes.copyCommand')} />
              </li>
            ))}
          </ul>
        </LayerCard>
      ) : null}
    </>
  )
}

function ExtendForm({ sandbox, onClose, onDone }: { sandbox: Sandbox; onClose: () => void; onDone: () => void }) {
  const { t, apiError } = useLocale()
  const [time, setTime] = useState('86400')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    try {
      await extendSandbox(sandbox.id, Number(time))
      toast.success(t('sandboxes.extended', { name: sandbox.name }))
      onDone()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }
  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('sandboxes.extendTitle', { name: sandbox.name })}</DialogTitle>
        <DialogDescription>{t('sandboxes.extendHint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('sandboxes.ends')}>
        {(field) => <FormSelect id={field.id} className="w-full" value={time} onValueChange={setTime} disabled={busy} options={DURATIONS.map((value) => ({ value, label: t(`sandboxes.t${value}` as MessageKey) }))} />}
      </FormField>
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('sandboxes.extend')}</Button>
      </DialogFooter>
    </form>
  )
}
