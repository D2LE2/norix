import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { Check, Copy, ExternalLink, Loader2Icon, Minus, Settings2, X } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { changes } from '../../../shared/lib/changes'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import type { ResourceChrome } from '../../dashboard/resource-chrome'
import { normalizeDomainStatus } from '../lib/domain-display'
import { domainState } from '../lib/domain-state'
import { getDomainPage, type DomainPage } from '../services/domain-page-api'
import { assignDomain, unassignDomain } from '../services/domains-api'

const REFRESH_MS = 5000
const PROXY = `docker run -d --name norix-edge --restart unless-stopped --network host \\
  -v norix_edge_data:/data -v norix_edge_config:/config \\
  caddy:2.8-alpine caddy run --resume`

type StepState = 'ok' | 'busy' | 'bad' | 'off'

/** A domain: what works, and the one thing that is left to do (#302). */
export function DomainDetailPage() {
  const { domainId = '' } = useParams()
  return <DomainView key={domainId} domainId={domainId} />
}

function DomainView({ domainId }: { domainId: string }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [domain, setDomain] = useState<DomainPage | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [removing, setRemoving] = useState(false)

  const refresh = useCallback(async () => {
    try {
      setDomain(await getDomainPage(domainId))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [domainId, apiError])

  useEffect(() => {
    let going = false
    const look = () => {
      // A look can take some seconds: it asks the DNS and the node.
      if (document.hidden || going) return
      going = true
      void refresh().finally(() => { going = false })
    }
    const first = window.setTimeout(look)
    const timer = window.setInterval(look, REFRESH_MS)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
    }
  }, [refresh])

  const failure = error ? <ErrorState what={t('infra.domain.kind')} message={error} onRetry={() => void refresh()} /> : null
  if (!domain) {
    return (
      <ResourceWorkspace chrome={null}>
        <h1 className="sr-only">{t('infra.domain.kind')}</h1>
        {failure ?? <LoadingRows rows={3} />}
        {failure ? <Button asChild variant="outline" className="self-start"><Link to="/domains">{t('common.back')}</Link></Button> : null}
      </ResourceWorkspace>
    )
  }
  const current = domain

  async function onRetry() {
    setBusy(true)
    try {
      await assignDomain({ workloadId: current.app_id, hostname: current.hostname, tlsMode: current.tls_mode })
      changes.emit()
      await refresh()
    } catch (cause) {
      toast.error(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  const status = normalizeDomainStatus(domain.status)
  const state = domainState(domain)
  const needsDns = domain.dns === 'missing' || (domain.dns === 'other' && domain.certificate !== 'ok')
  const appPath = `/projects/${domain.project_id}/workloads/${domain.app_id}`

  // After a step that waits for the person, the next ones cannot work yet.
  const dnsStep: StepState = needsDns ? 'bad' : domain.dns === 'unknown' ? 'off' : 'ok'
  const proxyStep: StepState = domain.no_proxy ? 'bad' : status === 'active' ? 'ok' : status === 'failed' ? 'bad' : 'busy'
  const certificateStep: StepState = domain.certificate === 'ok' || (domain.certificate === 'internal' && status === 'active')
    ? 'ok'
    : needsDns || domain.no_proxy || domain.certificate === 'unknown' || status !== 'active' ? 'off' : domain.certificate === 'closed' ? 'bad' : 'busy'
  const appStep: StepState = domain.app_status === 'running' ? 'ok' : ['deploying', 'building', 'pending', 'queued'].includes(domain.app_status) ? 'busy' : 'bad'

  const chrome: ResourceChrome = {
    id: domain.id,
    name: domain.hostname,
    kind: t('infra.domain.kind'),
    status: { ok: 'active', busy: 'pending', err: 'failed', warn: 'degraded', idle: 'idle', asleep: 'asleep' }[state.tone],
    statusLabel: t(state.label),
    crumbs: [{ label: t('nav.domains'), to: '/domains' }, { label: domain.hostname }],
    actions: (
      <div className="flex flex-wrap gap-2">
        {state.tone === 'ok' ? (
          <Button asChild size="sm">
            <a href={domain.url} target="_blank" rel="noopener noreferrer"><ExternalLink data-icon="inline-start" aria-hidden />{t('domains.open')}</a>
          </Button>
        ) : null}
        <Button type="button" size="sm" variant="destructive" disabled={status === 'deleting'} onClick={() => setRemoving(true)}>{t('domains.remove')}</Button>
      </div>
    ),
    menu: { groups: [{ items: [{ to: `/domains/${domain.id}`, label: t('infra.domain.kind'), icon: Settings2, end: true }] }] },
  }

  return (
    <ResourceWorkspace chrome={chrome} summary={<>{t('domains.opens')} <Link to={appPath} className="underline underline-offset-4">{domain.app_name}</Link></>}>
      {failure}
      {domain.no_proxy ? (
        <LayerCard title={t('domains.noProxyTitle', { node: domain.node })} description={t('domains.noProxyBody')}>
          <Copyable text={PROXY} label={t('nodes.new.copy')} block />
        </LayerCard>
      ) : needsDns && !(domain.dns === 'other' && status === 'failed') ? (
        <LayerCard title={t('domains.record')} description={t('domains.recordHint')}>
          <dl className="grid gap-4 text-sm sm:grid-cols-3">
            <Fact name={t('domains.record.type')}>{domain.address.includes(':') ? 'AAAA' : 'A'}</Fact>
            <Fact name={t('ui.name')}><Copyable text={domain.hostname} label={t('domains.record.copyName')} /></Fact>
            <Fact name={t('domains.record.value')}>
              {domain.address ? <Copyable text={domain.address} label={t('domains.record.copyValue')} /> : domain.node ? t('domains.record.ofNode', { node: domain.node }) : t('domains.record.noNode')}
            </Fact>
          </dl>
          {domain.dns === 'other' ? <p className="mt-4 text-sm text-fg-dim [overflow-wrap:anywhere]">{t(domain.found.length ? 'domains.record.other' : 'domains.record.otherHidden', { found: domain.found.join(', ') })}</p> : null}
        </LayerCard>
      ) : status === 'failed' ? (
        <LayerCard title={t('domains.failed')} description={appStep === 'ok' ? domain.last_error : t('domains.failedApp', { app: domain.app_name })}>
          <Button type="button" variant="outline" disabled={busy} onClick={() => void onRetry()}>{t('domains.retry')}</Button>
        </LayerCard>
      ) : certificateStep === 'bad' ? (
        <LayerCard title={t('domains.closed', { node: domain.node })}><p className="text-sm text-fg-dim">{t('domains.closedHint')}</p></LayerCard>
      ) : null}
      <LayerCard title={t('domains.steps')}>
        <ol className="flex flex-col gap-4">
          <Step state={dnsStep} title={t(domain.dns === 'local' ? 'domains.step.local' : 'domains.step.dns')} />
          <Step state={proxyStep} title={t('domains.step.proxy')} />
          <Step state={certificateStep} title={t(domain.certificate === 'internal' ? 'domains.step.internal' : 'domains.step.certificate')} />
          <Step state={appStep} title={t('domains.step.app', { app: domain.app_name })} />
        </ol>
      </LayerCard>
      <ConfirmDestructiveDialog
        open={removing}
        onOpenChange={setRemoving}
        title={t('domains.removeTitle')}
        description={t('domains.removeBody', { hostname: domain.hostname })}
        actionLabel={t('domains.remove')}
        onConfirm={() => unassignDomain(domain.id)}
        success={t('destroy.domain', { name: domain.hostname })}
        onDone={() => {
          changes.emit()
          navigate('/domains')
        }}
      />
    </ResourceWorkspace>
  )
}

const STEPS: Record<StepState, { icon: ReactNode; label: MessageKey; tone: string }> = {
  ok: { icon: <Check aria-hidden />, label: 'domains.step.ok', tone: 'text-brand-text' },
  busy: { icon: <Loader2Icon className="animate-spin" aria-hidden />, label: 'domains.step.busy', tone: 'text-fg-dim' },
  bad: { icon: <X aria-hidden />, label: 'domains.step.bad', tone: 'text-err' },
  off: { icon: <Minus aria-hidden />, label: 'domains.step.off', tone: 'text-fg-faint' },
}

function Step({ state, title }: { state: StepState; title: string }) {
  const { t } = useLocale()
  const { icon, label, tone } = STEPS[state]
  return (
    <li className="flex items-center gap-3 text-sm">
      <span className={`shrink-0 [&_svg]:size-5 ${tone}`}>{icon}</span>
      <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{title}</span>
      <span className={tone}>{t(label)}</span>
    </li>
  )
}

function Fact({ name, children }: { name: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-fg-dim">{name}</dt>
      <dd className="mt-1 [overflow-wrap:anywhere]">{children}</dd>
    </div>
  )
}

function Copyable({ text, label, block }: { text: string; label: string; block?: boolean }) {
  const { t } = useLocale()
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(t('common.copied'))
    } catch {
      toast.error(t('nodes.new.copyFailed'))
    }
  }
  if (block) {
    return (
      <>
        <pre className="nx-mono overflow-x-auto rounded-lg bg-hover p-4 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">{text}</pre>
        <Button type="button" className="mt-4" onClick={() => void copy()}><Copy data-icon="inline-start" aria-hidden />{label}</Button>
      </>
    )
  }
  return (
    <span className="flex items-center gap-1">
      <code className="nx-mono min-w-0">{text}</code>
      <Button type="button" size="icon-sm" variant="ghost" aria-label={label} onClick={() => void copy()}><Copy aria-hidden /></Button>
    </span>
  )
}
