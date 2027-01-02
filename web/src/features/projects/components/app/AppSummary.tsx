import { useEffect, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { ArrowRight, ExternalLink } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { DomainRoute } from '../../../../gen/v1/workload_pb'
import { useLocale } from '../../../../shared/i18n'
import { appUrl } from '../../../../shared/lib/app-url'
import { StatusBadge } from '../../../../shared/ui/StatusBadge'
import { UsageSection } from '../../../usage/UsageSection'
import { listDomains } from '../../../domains/services/domains-api'
import { stripAutoscaleKeys } from '../../lib/autoscale-env'
import { notWaking, shownStatus } from '../../lib/idle'
import { fromGit } from '../../services/app-page-api'
import { DeployProgressSteps } from '../DeployProgressSteps'
import { DeploymentTable } from './AppDeployments'
import { IdleState, IdleSummary, useMayChange } from './AppIdle'
import { Part, type AppSectionProps } from './parts'

const BUSY = ['pending', 'building', 'deploying']
const HIDDEN_KEY = 'norix-next-steps-hidden'

function hiddenApps(): string[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(HIDDEN_KEY) ?? '[]')
    return Array.isArray(saved) ? saved.filter((item) => typeof item === 'string') : []
  } catch {
    return []
  }
}

/** Does it work, where is it, and what is next (#300). */
export function AppSummary({ onRetry, onChanged, ...props }: AppSectionProps & { onRetry: () => void; onChanged: () => void }) {
  const { t } = useLocale()
  const { app, base, canDeploy } = props
  const mayChange = useMayChange()
  const [domains, setDomains] = useState<DomainRoute[] | null>(null)
  useEffect(() => {
    let cancelled = false
    listDomains(app.projectId).then((items) => { if (!cancelled) setDomains(items.filter((item) => item.workloadId === app.id)) }, () => undefined)
    return () => { cancelled = true }
  }, [app.projectId, app.id])

  const domain = domains?.find((item) => item.status === 'active') ?? domains?.[0]
  const works = domain?.status === 'active'
  const url = works ? domain.httpsUrl || `https://${domain.hostname}` : appUrl(app.endpoint)

  return (
    <>
      {BUSY.includes(app.status) && app.desiredGeneration > 0n ? (
        <div>
          <DeployProgressSteps status={app.status} fromGit={fromGit(app)} />
          <p className="mt-4 text-sm text-fg-dim">{t(app.ready ? 'app.busyReady' : 'app.busy')}</p>
        </div>
      ) : notWaking(app) || ['asleep', 'waking'].includes(app.status) || (app.status === 'stopped' && app.idle?.seconds) ? (
        <IdleState app={app} base={base} />
      ) : app.status === 'failed' ? (
        <Failed {...props} onRetry={onRetry} />
      ) : null}

      <Part title={t('app.access')}>
        <div className="nx-card">
          <div className="nx-well flex flex-wrap items-center justify-between gap-3">
            {url ? (
              <>
                <strong className="nx-mono min-w-0 [overflow-wrap:anywhere]">{url}</strong>
                <div className="flex flex-wrap items-center gap-2">
                  {domains && !domain ? (
                    <Button asChild variant="outline"><Link to={`${base}/domains`}>{t('app.next.domain')}</Link></Button>
                  ) : null}
                  <Button asChild variant="outline">
                    <a href={url} target="_blank" rel="noreferrer">{t('app.open')}<ExternalLink data-icon="inline-end" aria-hidden /></a>
                  </Button>
                </div>
              </>
            ) : (
              <p className="text-sm text-fg-dim">{t('app.noAddress')}</p>
            )}
            {domain && !works ? (
              <p className="w-full text-sm text-err">
                {t('app.domainFails', { name: domain.hostname })} <Link className="underline underline-offset-4" to={`/domains/${domain.id}`}>{t('app.seeWhy')}</Link>
              </p>
            ) : null}
          </div>
        </div>
      </Part>

      <IdleSummary app={app} base={base} />

      <UsageSection
        path={`/apps/${app.id}/usage`}
        replicas={app.replicaCount}
        quiet={app.status === 'asleep' ? 'usage.asleep' : app.status === 'stopped' ? 'usage.stopped' : undefined}
        app={app}
        mayChange={mayChange}
        canDeploy={canDeploy}
      />

      {domains ? <NextSteps key={app.id} app={app} base={base} hasDomain={domains.length > 0} /> : null}

      <Part title={t('appDetail.summary.section.placement')}>
        <div className="nx-card">
          <ul className="nx-well nx-well--flush divide-y divide-[var(--nx-divider)]">
            {app.placements.length ? (
              app.placements.map((replica) => (
                <li key={replica.index} className="flex flex-wrap items-center gap-x-6 gap-y-1 px-(--nx-pad) py-3 text-sm">
                  <span className="min-w-32 font-medium text-fg [overflow-wrap:anywhere]">{replica.nodeName || t('appDetail.replica.noNode')}</span>
                  <StatusBadge status={replica.status === 'running' ? shownStatus(app) : replica.status} label={app.status === 'asleep' ? t('idle.place') : undefined} />
                  {app.placements.length > 1 && replica.ready && replica.endpoint ? (
                    <a className="nx-mono text-xs underline underline-offset-4 [overflow-wrap:anywhere]" href={appUrl(replica.endpoint)} target="_blank" rel="noreferrer">{appUrl(replica.endpoint)}</a>
                  ) : null}
                </li>
              ))
            ) : (
              <li className="px-(--nx-pad) py-3 text-sm text-fg-dim">{t('appDetail.replica.noNode')}</li>
            )}
          </ul>
        </div>
      </Part>

      <Part title={t('app.lastDeployments')} action={<Link className="text-sm underline underline-offset-4" to={`${base}/deployments`}>{t('app.seeAll')}</Link>}>
        <DeploymentTable app={app} canDeploy={canDeploy} limit={3} onChanged={onChanged} />
      </Part>
    </>
  )
}

/** Why it failed, and the form to correct the most common cause: the name of the image. */
function Failed({ app, base, busy, canDeploy, save, error, onRetry }: AppSectionProps & { onRetry: () => void }) {
  const { t, apiError } = useLocale()
  const git = fromGit(app)
  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    void save({ imageOrSource: String(new FormData(event.currentTarget).get('image') ?? '').trim() }, true)
  }
  return (
    <section role="alert" className="rounded-2xl bg-err-wash p-(--nx-pad)">
      <h2 className="nx-card-title">{t(app.ready ? 'appDetail.failedStillRunning' : 'appDetail.failedNotRunning')}</h2>
      {app.lastError ? <p className="nx-mono mt-2 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">{app.lastError.startsWith('variable "') ? apiError(app.lastError) : app.lastError}</p> : null}
      <form className="mt-4 flex max-w-xl flex-col gap-4" onSubmit={onSubmit}>
        {git ? null : (
          <Field>
            <FieldLabel htmlFor="fix-image">{t('ui.image')}</FieldLabel>
            <Input id="fix-image" name="image" required autoComplete="off" spellCheck={false} defaultValue={app.imageOrSource} />
          </Field>
        )}
        {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
        <div className="flex flex-wrap gap-2">
          {git ? null : <Button type="submit" disabled={busy || !canDeploy}>{t('app.fixAndDeploy')}</Button>}
          <Button type="button" variant={git ? 'default' : 'outline'} disabled={busy || !canDeploy} onClick={onRetry}>{t('app.retry')}</Button>
          <Button asChild variant="outline"><Link to={git ? `${base}/deployments` : `${base}/logs`}>{t(git ? 'app.seeBuild' : 'app.seeLog')}</Link></Button>
        </div>
      </form>
    </section>
  )
}

function NextSteps({ app, base, hasDomain }: Pick<AppSectionProps, 'app' | 'base'> & { hasDomain: boolean }) {
  const { t } = useLocale()
  const [hidden, setHidden] = useState(() => hiddenApps().includes(app.id))
  const steps = [
    { id: 'domain', title: t('app.next.domain'), text: t('app.next.domainHint'), done: hasDomain, to: `${base}/domains` },
    { id: 'variables', title: t('app.next.variables'), text: t('app.next.variablesHint'), done: Object.keys(stripAutoscaleKeys(app.envVars)).length > 0, to: `${base}/environment-variables` },
  ].filter((step) => !step.done)
  if (hidden || !steps.length) return null
  function hide() {
    // Only the last ones: the list must not grow for ever.
    localStorage.setItem(HIDDEN_KEY, JSON.stringify([...hiddenApps(), app.id].slice(-200)))
    setHidden(true)
  }
  return (
    <Part title={t('app.next')} action={<Button type="button" variant="ghost" size="sm" onClick={hide}>{t('app.next.hide')}</Button>}>
      <div className="nx-card">
        <ul className="nx-well nx-well--flush divide-y divide-[var(--nx-divider)]">
          {steps.map((step) => (
            <li key={step.id}>
              <Link to={step.to} className="flex items-center justify-between gap-4 px-(--nx-pad) py-3 hover:bg-hover">
                <span className="min-w-0">
                  <span className="block text-sm font-medium text-fg">{step.title}</span>
                  <span className="block text-sm text-fg-dim">{step.text}</span>
                </span>
                <ArrowRight className="size-4 shrink-0 text-fg-faint" aria-hidden />
              </Link>
            </li>
          ))}
        </ul>
      </div>
    </Part>
  )
}
