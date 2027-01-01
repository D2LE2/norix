import { useEffect, useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useLocale, type MessageKey } from '../../../../shared/i18n'
import { FormSelect } from '../../../../shared/ui/FormSelect'
import { LayerCard } from '../../../../shared/ui/LayerCard'
import { IdentityCard } from '../../../identity/IdentityCard'
import { GitLinkPanel } from '../../../repositories/components/GitLinkPanel'
import { getGitLink, type GitLink } from '../../../repositories/services/git-api'
import { MoreOptions } from '../../../resources/ConfigureResourcePage'
import { applyAutoscaleToEnv, parseAutoscaleForm, type AutoscaleForm } from '../../lib/autoscale-env'
import { readHealth, writeHealth, type HealthKind } from '../../lib/health-check'
import { fromGit } from '../../services/app-page-api'
import { DEFAULT_MEMORY_MB, MemoryField } from '../MemoryField'
import { NodeField } from '../NodeField'
import { DeployKeyPanel } from '../DeployKey'
import { WebhooksPanel } from '../WebhooksPanel'
import { IdleSettings } from './AppIdle'
import { SaveButtons, wantsDeploy, type AppSectionProps } from './parts'

const LIMITS: { id: keyof Omit<AutoscaleForm, 'enabled'>; text: MessageKey; min: number; max?: number }[] = [
  { id: 'minReplicas', text: 'appDetail.autoscaler.min', min: 1, max: 32 },
  { id: 'maxReplicas', text: 'appDetail.autoscaler.max', min: 1, max: 32 },
  { id: 'cpuTarget', text: 'appDetail.autoscaler.cpu', min: 0, max: 100 },
  { id: 'memTarget', text: 'appDetail.autoscaler.memory', min: 0, max: 100 },
  { id: 'rpsTarget', text: 'appDetail.autoscaler.rps', min: 0 },
  { id: 'cooldownMs', text: 'appDetail.autoscaler.cooldown', min: 0 },
]

/** What the app is made of. What few people change is folded (#300). */
export function AppSettings({ app, base, busy, canDeploy, error, save, onDelete }: AppSectionProps & { onDelete: () => void }) {
  const { t } = useLocale()
  const git = fromGit(app)
  const [memory, setMemory] = useState(Number(app.memoryLimitMb) || DEFAULT_MEMORY_MB)
  const [nodeId, setNodeId] = useState(app.preferredNodeId ?? '')
  const [strategy, setStrategy] = useState(app.scheduleStrategy || 'spread')
  const [update, setUpdate] = useState(app.updateStrategy || 'rolling')
  const [health, setHealth] = useState<HealthKind>(() => readHealth(app.probeSpecJson).check)
  const [replicas, setReplicas] = useState(String(app.replicaCount || 1))
  const tooMany = !!app.idle?.seconds && Number(replicas) > 1
  const [autoscale, setAutoscale] = useState(() => parseAutoscaleForm(app.envVars))
  // null: it does not come from a connected account.
  const [link, setLink] = useState<GitLink | null | undefined>()
  useEffect(() => {
    let cancelled = false
    getGitLink(app.id).then((found) => { if (!cancelled) setLink(found) }, () => { if (!cancelled) setLink(null) })
    return () => { cancelled = true }
  }, [app.id, app.gitUrl])

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (tooMany) return
    const form = new FormData(event.currentTarget)
    const text = (name: string) => String(form.get(name) ?? '').trim()
    const number = (name: string, otherwise: number) => (text(name) === '' ? otherwise : Number(text(name)))
    const before = parseAutoscaleForm(app.envVars)
    void save(
      {
        name: text('name'),
        ...(git ? { gitUrl: text('gitUrl'), gitRef: text('gitRef') || 'main', dockerfilePath: text('dockerfile') || 'Dockerfile' } : { imageOrSource: text('image') }),
        containerPort: number('port', 80),
        replicaCount: number('replicas', 1),
        memoryLimitMb: BigInt(memory || DEFAULT_MEMORY_MB),
        preferredNodeId: nodeId,
        probeSpecJson: health === 'custom' ? text('probes') : writeHealth(app.probeSpecJson, health, text('healthPath')),
        updateStrategy: update,
        maxSurge: number('surge', 1),
        maxUnavailable: number('unavailable', 0),
        scheduleStrategy: strategy,
        preferredZone: text('zone') || 'default',
        preferredHostPort: number('hostPort', 0),
        // Without a change here, its variables stay as they are.
        ...(autoscale.enabled || before.enabled ? { envVars: applyAutoscaleToEnv(app.envVars, autoscale) } : {}),
      },
      wantsDeploy(event.nativeEvent),
    )
  }

  return (
    <>
      <LayerCard title={t('ui.settings')}>
        <form className="max-w-3xl" onSubmit={onSubmit}>
          <div className="grid gap-6 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="edit-name">{t('ui.name')}</FieldLabel>
              <Input id="edit-name" name="name" required autoComplete="off" defaultValue={app.name} />
            </Field>
            {git ? (
              <>
                <Field>
                  <FieldLabel htmlFor="edit-git">{t('ui.gitUrl')}</FieldLabel>
                  <Input id="edit-git" name="gitUrl" required autoComplete="off" spellCheck={false} defaultValue={app.gitUrl} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="edit-ref">{t('ui.gitRef')}</FieldLabel>
                  <Input id="edit-ref" name="gitRef" autoComplete="off" spellCheck={false} defaultValue={app.gitRef || 'main'} />
                </Field>
              </>
            ) : (
              <Field>
                <FieldLabel htmlFor="edit-image">{t('ui.image')}</FieldLabel>
                <Input id="edit-image" name="image" required autoComplete="off" spellCheck={false} defaultValue={app.imageOrSource} />
              </Field>
            )}
            <Field>
              <FieldLabel htmlFor="edit-port">{t('app.port')}</FieldLabel>
              <Input id="edit-port" name="port" type="number" min={1} max={65535} required defaultValue={app.containerPort || 80} />
            </Field>
            <Field>
              <FieldLabel htmlFor="edit-replicas">{t('ui.replicas')}</FieldLabel>
              <Input id="edit-replicas" name="replicas" type="number" min={1} max={32} required value={replicas} onChange={(event) => setReplicas(event.target.value)} aria-invalid={tooMany} aria-describedby={tooMany ? 'edit-replicas-why' : undefined} />
              {tooMany ? <p id="edit-replicas-why" role="alert" className="text-sm text-err">{t('idle.onlyOne')}</p> : null}
            </Field>
            <MemoryField id="edit-memory" value={memory} onChange={setMemory} />
            <NodeField id="edit-node" value={nodeId} onChange={setNodeId} />
            <Field>
              <FieldLabel htmlFor="edit-health">{t('app.health')}</FieldLabel>
              <FormSelect
                id="edit-health"
                value={health}
                onValueChange={(value) => setHealth(value as HealthKind)}
                options={[
                  { value: 'http', label: t('app.health.page') },
                  { value: 'tcp', label: t('app.health.port') },
                  { value: 'none', label: t('app.health.none') },
                  { value: 'custom', label: t('app.health.custom') },
                ]}
              />
            </Field>
            {health === 'http' ? (
              <Field>
                <FieldLabel htmlFor="edit-health-path">{t('app.health.path')}</FieldLabel>
                <Input id="edit-health-path" name="healthPath" autoComplete="off" spellCheck={false} defaultValue={readHealth(app.probeSpecJson).path} />
              </Field>
            ) : null}
          </div>
          {health === 'custom' ? (
            <Field className="mt-6">
              <FieldLabel htmlFor="edit-probes">{t('appDetail.health.json')}</FieldLabel>
              <textarea id="edit-probes" name="probes" rows={6} spellCheck={false} className="nx-mono w-full rounded-lg border border-input bg-transparent px-3 py-2 text-sm" defaultValue={app.probeSpecJson} />
              <p className="text-sm text-fg-faint">{t('appDetail.health.help')}</p>
            </Field>
          ) : null}

          <MoreOptions>
            <div className="grid gap-6 sm:grid-cols-2">
              {git ? (
                <Field>
                  <FieldLabel htmlFor="edit-dockerfile">Dockerfile</FieldLabel>
                  <Input id="edit-dockerfile" name="dockerfile" autoComplete="off" spellCheck={false} defaultValue={app.dockerfilePath || 'Dockerfile'} />
                </Field>
              ) : null}
              <Field>
                <FieldLabel htmlFor="edit-host-port">{t('appDetail.field.preferredHostPort')}</FieldLabel>
                <Input id="edit-host-port" name="hostPort" type="number" min={1} max={65535} placeholder={t('appDetail.field.hostPortAuto')} defaultValue={app.preferredHostPort || ''} />
                <p className="text-xs text-fg-faint">{t('appDetail.field.hostPortHint')}</p>
              </Field>
              <Field>
                <FieldLabel htmlFor="edit-update-strategy">{t('appDetail.update')}</FieldLabel>
                <FormSelect
                  id="edit-update-strategy"
                  value={update}
                  onValueChange={setUpdate}
                  options={[
                    { value: 'rolling', label: t('appDetail.update.rolling') },
                    { value: 'recreate', label: t('appDetail.update.recreate') },
                  ]}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="edit-max-surge">{t('appDetail.update.surge')}</FieldLabel>
                <Input id="edit-max-surge" name="surge" type="number" min={0} max={32} defaultValue={app.maxSurge} />
              </Field>
              <Field>
                <FieldLabel htmlFor="edit-max-unavail">{t('appDetail.update.unavailable')}</FieldLabel>
                <Input id="edit-max-unavail" name="unavailable" type="number" min={0} max={32} defaultValue={app.maxUnavailable} />
              </Field>
              <Field>
                <FieldLabel htmlFor="edit-strategy">{t('ui.strategy')}</FieldLabel>
                <FormSelect
                  id="edit-strategy"
                  value={strategy}
                  onValueChange={setStrategy}
                  options={[
                    { value: 'spread', label: t('ui.spread') },
                    { value: 'binpack', label: t('ui.together') },
                  ]}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="edit-zone">{t('ui.zone')}</FieldLabel>
                <Input id="edit-zone" name="zone" autoComplete="off" defaultValue={app.preferredZone || 'default'} />
              </Field>
            </div>
            <div>
              <label className="flex items-center gap-2 text-sm font-medium">
                <input type="checkbox" className="size-4 accent-primary" checked={autoscale.enabled} onChange={(event) => setAutoscale({ ...autoscale, enabled: event.target.checked })} />
                {t('appDetail.autoscaler.on')}
              </label>
              <p className="mt-1 text-sm text-fg-faint">{t('appDetail.autoscaler.help')}</p>
              {autoscale.enabled ? (
                <div className="mt-4 grid gap-6 sm:grid-cols-2">
                  {LIMITS.map((limit) => (
                    <Field key={limit.id}>
                      <FieldLabel htmlFor={`edit-as-${limit.id}`}>{t(limit.text)}</FieldLabel>
                      <Input
                        id={`edit-as-${limit.id}`}
                        type="number"
                        required
                        min={limit.min}
                        max={limit.max}
                        value={autoscale[limit.id]}
                        onChange={(event) => setAutoscale({ ...autoscale, [limit.id]: Number(event.target.value) })}
                      />
                    </Field>
                  ))}
                </div>
              ) : null}
            </div>
          </MoreOptions>
          <SaveButtons busy={busy} canDeploy={canDeploy} error={error} />
        </form>
      </LayerCard>
      <IdleSettings app={app} base={base} />
      {link ? <GitLinkPanel key={link.connection_id} app={app.id} link={link} /> : null}
      {app.sourceKind === 'git' && link === null ? <DeployKeyPanel owner={`apps/${app.id}`} gitUrl={app.gitUrl} onSsh={(gitUrl) => void save({ gitUrl }, false)} /> : null}
      {app.sourceKind === 'git' && link !== undefined ? <WebhooksPanel key={app.id} workloadId={app.id} branch={app.gitRef || 'main'} connected={link !== null} /> : null}
      <IdentityCard app={app} canDeploy={canDeploy} save={save} />
      <LayerCard title={t('appDetail.deleteAppTitle')} description={t('appDetail.deleteAppDesc')}>
        <Button type="button" variant="destructive" onClick={onDelete}>{t('appDetail.deleteAppTitle')}</Button>
      </LayerCard>
    </>
  )
}
