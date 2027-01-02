import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { AppTemplate, Workload } from '../../gen/v1/workload_pb'
import { useLocale } from '../../shared/i18n'
import '../../shared/i18n/domain-proof'
import { nodeCanRunContainers } from '../../shared/lib/format'
import { FormField } from '../../shared/ui/Form'
import { FormSelect } from '../../shared/ui/FormSelect'
import { PageHeader } from '../../shared/ui/PageHeader'
import { LoadingRows } from '../../shared/ui/States'
import { DatabaseMemorySelect } from '../databases/components/DatabaseMemory'
import { DB_CATALOG } from '../databases/lib/database-display'
import { createManagedDatabase } from '../databases/services/databases-api'
import { listNodes } from '../nodes/services/nodes-api'
import { DeployKeyDialog } from '../projects/components/DeployKey'
import { EnvVarsEditor, envRowsToMap, type EnvRow } from '../projects/components/EnvVarsEditor'
import { toSsh, usesSsh } from '../projects/lib/git-address'
import { createDeployKey } from '../projects/services/deploy-key-api'
import { MemoryField } from '../projects/components/MemoryField'
import { NodeField } from '../projects/components/NodeField'
import { VolumeMountsEditor, volumeRowsToMounts, type VolumeRow } from '../projects/components/VolumeMountsEditor'
import {
  createWorkload,
  deployAppTemplate,
  deployFromGit,
  deployWorkload,
  listAppTemplates,
  listEnvironments,
  listProjects,
} from '../projects/services/projects-api'
import { baseName, CODE, DATABASES, portOf, SERVICE_PREFIX, SERVICE_TEXT } from './catalog'
import { RepositoryPicker, type Picked } from '../repositories/components/RepositoryPicker'
import { WhenFields } from '../repositories/components/WhenFields'
import { listConnections, saveGitLink, type Connection } from '../repositories/services/git-api'
import { JobForm } from '../jobs/components/JobForm'
import { ComposeForm } from './ComposeForm'
import { Steps } from './Steps'

export type Target = { projectId: string; projectName: string; environmentId: string; environmentName: string; hasNode: boolean }

/** Step 2: a few fields, the rest under "More options", and one button that deploys (#331). */
export function ConfigureResourcePage() {
  const { t, apiError } = useLocale()
  const { projectId = '', kind = '' } = useParams()
  const [params] = useSearchParams()
  const [target, setTarget] = useState<Target | null>(null)
  const [template, setTemplate] = useState<AppTemplate | null>(null)
  const [error, setError] = useState('')
  const wanted = params.get('env') ?? ''
  const templateId = kind.startsWith(SERVICE_PREFIX) ? kind.slice(SERVICE_PREFIX.length) : ''
  const code = CODE.find((item) => item.id === kind)
  const database = DATABASES.find((item) => item.id === kind)

  useEffect(() => {
    let cancelled = false
    void Promise.all([listProjects(), listEnvironments(projectId), listNodes(), templateId ? listAppTemplates() : []])
      .then(([projects, environments, nodes, templates]) => {
        if (cancelled) return
        const environment =
          environments.find((item) => item.id === wanted || item.slug === wanted) ??
          environments.find((item) => item.slug === 'production') ??
          environments[0]
        const found = templates.find((item) => item.id === templateId) ?? null
        if (templateId && !found) {
          setError(t('create.noService'))
          return
        }
        setTemplate(found)
        setTarget({
          projectId,
          projectName: projects.find((item) => item.id === projectId)?.name ?? '',
          environmentId: environment?.id ?? '',
          environmentName: environment?.name ?? '',
          hasNode: nodes.some((node) => nodeCanRunContainers(node)),
        })
      })
      .catch((cause) => {
        if (!cancelled) setError(apiError(cause))
      })
    return () => {
      cancelled = true
    }
  }, [projectId, wanted, templateId, t, apiError])

  const back = `/projects/${projectId}/new${wanted ? `?env=${encodeURIComponent(wanted)}` : ''}`
  if (!code && !database && !templateId) return <Navigate to={back} replace />

  const title = database ? t('create.databaseTitle', { name: database.name }) : code ? t(code.title) : template ? t('create.serviceTitle', { name: template.name }) : t('shell.services')
  const text = SERVICE_TEXT[templateId]
  const about = database ? t(database.desc) : code ? t(code.desc) : text ? t(text.desc) : template?.description

  return (
    <div>
      <Steps current={1} />
      <PageHeader title={title} description={about} />
      {error ? (
        <Alert variant="destructive" className="mb-6">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {!target ? (
        error ? null : <LoadingRows rows={4} />
      ) : (
        <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(260px,320px)]">
          <div className="nx-card min-w-0">
            <div className="nx-well">
              {!target.hasNode ? (
                <Alert className="mb-6">
                  <AlertDescription>
                    {t('create.noNode')}{' '}
                    <Link to="/nodes/new" className="font-medium text-brand-text underline underline-offset-4">
                      {t('home.connectNode')}
                    </Link>
                  </AlertDescription>
                </Alert>
              ) : null}
              {database ? <DatabaseForm target={target} engine={database.id} back={back} /> : null}
              {kind === 'git' ? <GitForm target={target} back={back} source={params.get('source') ?? ''} /> : null}
              {kind === 'image' ? <ImageForm target={target} back={back} source={params.get('source') ?? ''} /> : null}
              {kind === 'compose' ? <ComposeForm target={target} back={back} /> : null}
              {kind === 'job' ? <JobForm target={target} back={back} /> : null}
              {template ? <ServiceForm key={template.id} target={target} template={template} back={back} /> : null}
            </div>
          </div>
          <Summary
            rows={[
              [t('ui.project'), target.projectName],
              [t('appTemplates.environment'), target.environmentName],
              ...(database
                ? ([[t('create.does.password'), t('create.does.passwordText')], [t('create.does.access'), t('create.does.accessText')]] as [string, string][])
                : []),
              ...(template ? ([[t('ui.image'), template.image]] as [string, string][]) : []),
              ...(template?.database
                ? ([[t('create.does.database'), t('create.does.databaseText', { name: DATABASES.find((item) => item.id === template.database)?.name ?? template.database })]] as [string, string][])
                : []),
              ...(kind === 'git' ? ([[t('create.does.build'), t('create.does.buildText')]] as [string, string][]) : []),
              ...(kind === 'git' || kind === 'image' ? ([[t('create.does.update'), t('create.does.updateText')]] as [string, string][]) : []),
            ]}
            notes={text?.notes ? t(text.notes) : text ? '' : (template?.notes ?? '')}
          />
        </div>
      )}
    </div>
  )
}

function Summary({ rows, notes }: { rows: [string, string][]; notes: string }) {
  const { t } = useLocale()
  return (
    <aside className="nx-card" aria-labelledby="create-summary">
      <div className="nx-well">
        <h2 id="create-summary" className="text-base font-[650] text-fg">{t('create.does')}</h2>
        <dl className="mt-4 flex flex-col gap-4 text-sm">
          {rows.map(([name, value]) => (
            <div key={name}>
              <dt className="text-fg-dim">{name}</dt>
              <dd className="font-medium text-fg [overflow-wrap:anywhere]">{value}</dd>
            </div>
          ))}
        </dl>
        {notes ? <p className="mt-4 border-t border-[var(--nx-divider)] pt-3 text-sm whitespace-pre-line text-fg-dim">{notes}</p> : null}
      </div>
    </aside>
  )
}

/** The fields that most people do not touch. An error inside opens them. */
export function MoreOptions({ children }: { children: ReactNode }) {
  const { t } = useLocale()
  return (
    <details className="mt-6 border-t border-[var(--nx-divider)] pt-4" onInvalidCapture={(event) => { event.currentTarget.open = true }}>
      <summary className="cursor-pointer py-1 font-[650] text-fg">{t('create.more')}</summary>
      <div className="mt-4 flex flex-col gap-6">{children}</div>
    </details>
  )
}

export function FormEnd({ busy, error, back, label, disabled }: { busy: boolean; error: string; back: string; label: string; disabled?: boolean }) {
  const { t } = useLocale()
  return (
    <>
      {error ? (
        <Alert variant="destructive" className="mt-6">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      <div className="mt-6 flex flex-wrap gap-2">
        <Button type="submit" size="lg" disabled={busy || disabled}>
          {busy ? <Loader2Icon className="animate-spin" data-icon="inline-start" /> : null}
          {label}
        </Button>
        <Button asChild size="lg" variant="outline">
          <Link to={back}>{t('common.back')}</Link>
        </Button>
      </div>
    </>
  )
}

/** Runs the form once at a time and keeps the message of the server. */
export function useCreate() {
  const { apiError } = useLocale()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const run = async (work: () => Promise<void>) => {
    setBusy(true)
    setError('')
    try {
      await work()
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }
  return { busy, error, run }
}

type FormProps = { target: Target; back: string }

/** Name that follows the source until the person writes another one. */
function useName(source: string) {
  const [typed, setTyped] = useState<string | null>(null)
  return [typed ?? baseName(source), setTyped] as const
}

function ImageForm({ target, back, source }: FormProps & { source: string }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const { busy, error, run } = useCreate()
  const [image, setImage] = useState(source)
  const [name, setName] = useName(image)
  const [port, setPort] = useState<string | null>(null)
  const [nodeId, setNodeId] = useState('')
  const [strategy, setStrategy] = useState('spread')
  const [envRows, setEnvRows] = useState<EnvRow[]>([])
  const [volumeRows, setVolumeRows] = useState<VolumeRow[]>([])

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    void run(async () => {
      const app = await createWorkload({
        projectId: target.projectId,
        environmentId: target.environmentId,
        name: name.trim(),
        imageOrSource: image.trim(),
        containerPort: Number(port ?? portOf(image)),
        preferredHostPort: Number(form.get('hostPort') || 0),
        memoryLimitMb: Number(form.get('memory')) || undefined,
        preferredNodeId: nodeId,
        replicaCount: Math.max(1, Number(form.get('replicas') || 1)),
        scheduleStrategy: strategy,
        preferredZone: String(form.get('zone') || 'default'),
        envVars: envRowsToMap(envRows),
        volumeMounts: volumeRowsToMounts(volumeRows, t('volumes.incomplete')),
      })
      // The app exists now: its page says what is missing and has the button to deploy again.
      await deployWorkload(app.id).catch((cause) => toast.error(apiError(cause)))
      navigate(`/projects/${target.projectId}/workloads/${app.id}`)
    })
  }

  return (
    <form onSubmit={onSubmit}>
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="workload-image">{t('ui.image')}</FieldLabel>
          <Input id="workload-image" required placeholder="nginx:alpine" value={image} onChange={(event) => setImage(event.target.value)} autoComplete="off" spellCheck={false} disabled={busy} />
          <p className="text-sm text-fg-dim">{t('create.imageHint')}</p>
        </Field>
        <div className="grid gap-6 sm:grid-cols-[1fr_180px]">
          <Field>
            <FieldLabel htmlFor="workload-name">{t('ui.name')}</FieldLabel>
            <Input id="workload-name" required value={name} onChange={(event) => setName(event.target.value)} autoComplete="off" disabled={busy} />
          </Field>
          <Field>
            <FieldLabel htmlFor="workload-port">{t('ui.containerPort')}</FieldLabel>
            <Input id="workload-port" type="number" min={1} max={65535} required value={port ?? portOf(image)} onChange={(event) => setPort(event.target.value)} disabled={busy} />
          </Field>
        </div>
      </FieldGroup>
      <MoreOptions>
        <EnvVarsEditor idPrefix="create-image-env" rows={envRows} onChange={setEnvRows} hint={t('envVars.help')} />
        <VolumeMountsEditor idPrefix="create-vol" rows={volumeRows} onChange={setVolumeRows} disabled={busy} />
        <MemoryField id="workload-memory" disabled={busy} />
        <NodeField id="workload-node" value={nodeId} onChange={setNodeId} disabled={busy} />
        <div className="grid gap-6 sm:grid-cols-2">
          <Field>
            <FieldLabel htmlFor="workload-replicas">{t('ui.replicas')}</FieldLabel>
            <Input id="workload-replicas" name="replicas" type="number" defaultValue={1} min={1} max={32} disabled={busy} />
          </Field>
          <Field>
            <FieldLabel htmlFor="workload-strategy">{t('ui.strategy')}</FieldLabel>
            <FormSelect id="workload-strategy" value={strategy} onValueChange={setStrategy} disabled={busy} options={[{ value: 'spread', label: t('ui.spread') }, { value: 'binpack', label: t('ui.together') }]} />
          </Field>
          <Field>
            <FieldLabel htmlFor="workload-host-port">{t('ui.nodePort')}</FieldLabel>
            <Input id="workload-host-port" name="hostPort" type="number" min={1} max={65535} disabled={busy} />
          </Field>
          <Field>
            <FieldLabel htmlFor="workload-zone">{t('ui.zone')}</FieldLabel>
            <Input id="workload-zone" name="zone" defaultValue="default" disabled={busy} />
          </Field>
        </div>
      </MoreOptions>
      <FormEnd busy={busy} error={error} back={back} label={t('create.deploy')} disabled={!target.hasNode || !target.environmentId} />
    </form>
  )
}

function GitForm({ target, back, source }: FormProps & { source: string }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const { busy, error, run } = useCreate()
  // Not known yet, or the accounts that a person can choose from.
  const [connections, setConnections] = useState<Connection[] | null>(null)
  const [pasting, setPasting] = useState(!!source)
  const [picked, setPicked] = useState<Picked | null>(null)
  const [when, setWhen] = useState({ push: true, pull: false })
  const [url, setUrl] = useState(source)
  const fromList = !pasting && !!connections?.length
  const [name, setName] = useName(fromList ? (picked?.repository.name ?? '') : url)
  const [nodeId, setNodeId] = useState('')
  const [envRows, setEnvRows] = useState<EnvRow[]>([])
  const [access, setAccess] = useState<'public' | 'private' | null>(null)
  // The app of a private repository, which waits until its key is in the repository.
  const [waiting, setWaiting] = useState<{ app: Workload; key: string } | null>(null)
  // An SSH link needs a key, also for a public repository.
  const isPrivate = access ? access === 'private' : usesSsh(url)
  const page = (app: Workload) => `/projects/${target.projectId}/workloads/${app.id}`

  useEffect(() => {
    let cancelled = false
    // Without the list, a person can still paste a link.
    listConnections().then((all) => { if (!cancelled) setConnections(all.filter((item) => item.ready)) }, () => { if (!cancelled) setConnections([]) })
    return () => { cancelled = true }
  }, [])

  async function build(app: Workload) {
    try {
      await deployFromGit({ workloadId: app.id, gitUrl: app.gitUrl, gitRef: app.gitRef, dockerfilePath: app.dockerfilePath, containerPort: app.containerPort })
      navigate(`${page(app)}/deployments`)
    } catch (cause) {
      toast.error(apiError(cause))
      navigate(page(app))
    }
  }

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const gitRef = fromList ? (picked?.branch ?? '') : String(form.get('gitRef') || 'main')
    const dockerfilePath = String(form.get('dockerfile') || 'Dockerfile')
    const containerPort = Number(form.get('port') || 80)
    void run(async () => {
      if (fromList && !picked) throw new Error(t('repositories.pickOne'))
      const gitUrl = fromList ? (picked?.repository.clone_url ?? '') : isPrivate ? toSsh(url) : url.trim()
      if (!gitUrl) throw new Error(t('deployKey.needSsh'))
      const app = await createWorkload({
        projectId: target.projectId,
        environmentId: target.environmentId,
        name: name.trim(),
        sourceKind: 'git',
        gitUrl,
        gitRef,
        dockerfilePath,
        containerPort,
        memoryLimitMb: Number(form.get('memory')) || undefined,
        preferredNodeId: nodeId,
        preferredHostPort: Number(form.get('hostPort') || 0),
        envVars: envRowsToMap(envRows),
      })
      const made = { ...app, gitUrl: app.gitUrl || gitUrl, gitRef, dockerfilePath, containerPort }
      if (fromList && picked) {
        try {
          await saveGitLink(app.id, { connection_id: picked.connection.id, repository_id: picked.repository.id, on_push: when.push, on_pull_request: when.pull })
        } catch (cause) {
          toast.error(apiError(cause), { duration: 15_000 })
          navigate(`${page(app)}/configuration`)
          return
        }
        return build(made)
      }
      if (!isPrivate) return build(made)
      try {
        setWaiting({ app: made, key: await createDeployKey(`apps/${app.id}`) })
      } catch (cause) {
        // The app exists now: its settings have the button to try again.
        toast.error(apiError(cause))
        navigate(`${page(app)}/configuration`)
      }
    })
  }

  if (!connections) return <LoadingRows rows={4} />
  return (
    <>
      {connections.length ? (
        <Button type="button" variant="outline" size="sm" className="mb-6" disabled={busy} onClick={() => setPasting(!pasting)}>{t(pasting ? 'repositories.fromList' : 'repositories.paste')}</Button>
      ) : (
        <div className="mb-6 flex flex-wrap items-center justify-between gap-3 rounded-2xl bg-hover px-(--nx-pad) py-4 text-sm">
          <p className="min-w-0 flex-1 basis-64"><strong className="block font-[650]">{t('repositories.offer')}</strong><span className="text-fg-dim">{t('repositories.offerHint')}</span></p>
          <Button asChild variant="outline"><Link to="/repositories">{t('repositories.offerGo')}</Link></Button>
        </div>
      )}
      <form onSubmit={onSubmit}>
        <FieldGroup>
          {fromList ? <RepositoryPicker connections={connections} value={picked} onChange={setPicked} disabled={busy} /> : <>
          <Field>
            <FieldLabel htmlFor="git-url">{t('create.repository')}</FieldLabel>
            <Input id="git-url" required placeholder="https://github.com/org/repo.git" value={url} onChange={(event) => setUrl(event.target.value)} autoComplete="off" spellCheck={false} disabled={busy} />
          </Field>
          <Field>
            <FieldLabel htmlFor="git-access">{t('create.access')}</FieldLabel>
            <FormSelect id="git-access" value={isPrivate ? 'private' : 'public'} onValueChange={(value) => setAccess(value as 'public' | 'private')} disabled={busy} options={[{ value: 'public', label: t('create.access.public') }, { value: 'private', label: t('create.access.private') }]} />
            <p className="text-sm text-fg-dim">{t('create.accessHint')}</p>
          </Field>
          </>}
          <Field>
            <FieldLabel htmlFor="git-name">{t('ui.name')}</FieldLabel>
            <Input id="git-name" required value={name} onChange={(event) => setName(event.target.value)} autoComplete="off" disabled={busy} />
          </Field>
          {fromList ? <WhenFields value={when} onChange={setWhen} disabled={busy} /> : null}
          <div className="grid gap-6 sm:grid-cols-2">
            {fromList ? null : (
              <Field>
                <FieldLabel htmlFor="git-ref">{t('ui.gitRef')}</FieldLabel>
                <Input id="git-ref" name="gitRef" defaultValue="main" disabled={busy} />
              </Field>
            )}
            <Field>
              <FieldLabel htmlFor="git-port">{t('ui.containerPort')}</FieldLabel>
              <Input id="git-port" name="port" type="number" min={1} max={65535} required defaultValue={80} disabled={busy} />
            </Field>
          </div>
        </FieldGroup>
        <MoreOptions>
          <EnvVarsEditor idPrefix="create-git-env" rows={envRows} onChange={setEnvRows} hint={t('envVars.help')} />
          <Field>
            <FieldLabel htmlFor="git-dockerfile">{t('ui.buildFile')}</FieldLabel>
            <Input id="git-dockerfile" name="dockerfile" defaultValue="Dockerfile" disabled={busy} />
          </Field>
          <MemoryField id="git-memory" disabled={busy} />
          <NodeField id="git-node" value={nodeId} onChange={setNodeId} disabled={busy} />
          <Field>
            <FieldLabel htmlFor="git-host-port">{t('ui.nodePort')}</FieldLabel>
            <Input id="git-host-port" name="hostPort" type="number" min={1} max={65535} disabled={busy} />
          </Field>
        </MoreOptions>
        <FormEnd busy={busy} error={error} back={back} label={t('create.deploy')} disabled={!target.hasNode || !target.environmentId} />
      </form>
      <DeployKeyDialog
        value={waiting?.key ?? ''}
        gitUrl={waiting?.app.gitUrl ?? ''}
        action={t('deployKey.doneDeploy')}
        busy={busy}
        onDone={() => { if (waiting) void run(() => build(waiting.app)) }}
        onLater={() => { if (waiting) navigate(page(waiting.app)) }}
      />
    </>
  )
}

const PLANS = { day: '0 3 * * *', hour: '0 * * * *', week: '0 3 * * 0', off: '' }

function DatabaseForm({ target, back, engine }: FormProps & { engine: string }) {
  const { t } = useLocale()
  const navigate = useNavigate()
  const { busy, error, run } = useCreate()
  const [name, setName] = useState(`${engine}-1`)
  const [plan, setPlan] = useState<keyof typeof PLANS>('day')
  const [memory, setMemory] = useState(512)

  function onSubmit(event: FormEvent) {
    event.preventDefault()
    const item = DB_CATALOG.find((entry) => entry.key === engine)
    if (!item) return
    void run(async () => {
      const made = await createManagedDatabase({ projectId: target.projectId, environmentId: target.environmentId, name: name.trim(), engine: item.engine, backupSchedule: PLANS[plan], memoryLimitMb: memory })
      navigate(`/databases/${made.id}`)
    })
  }

  return (
    <form onSubmit={onSubmit}>
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="db-name">{t('ui.name')}</FieldLabel>
          <Input id="db-name" required value={name} onChange={(event) => setName(event.target.value)} autoComplete="off" disabled={busy} />
          <p className="text-sm text-fg-dim">{t('create.databaseNameHint')}</p>
        </Field>
        <Field>
          <FieldLabel htmlFor="db-plan">{t('create.backups')}</FieldLabel>
          <FormSelect
            id="db-plan"
            value={plan}
            onValueChange={(value) => setPlan(value as keyof typeof PLANS)}
            disabled={busy}
            options={[
              { value: 'day', label: t('create.backups.day') },
              { value: 'hour', label: t('databases.plan.hour') },
              { value: 'week', label: t('create.backups.week') },
              { value: 'off', label: t('databases.plan.off') },
            ]}
          />
          <p className="text-sm text-fg-dim">{t('create.backupsHint')}</p>
        </Field>
      </FieldGroup>
      <MoreOptions>
        <FormField label={t('usage.raiseField')} help={t('usage.limitWhy')}>
          {(field) => <DatabaseMemorySelect {...field} value={memory} disabled={busy} onChange={setMemory} />}
        </FormField>
      </MoreOptions>
      <FormEnd busy={busy} error={error} back={back} label={t('create.databaseSubmit')} disabled={!target.hasNode} />
    </form>
  )
}

function ServiceForm({ target, back, template }: FormProps & { template: AppTemplate }) {
  const { t } = useLocale()
  const navigate = useNavigate()
  const { busy, error, run } = useCreate()
  const [name, setName] = useState(template.defaultWorkloadName || template.id)
  const form = useRef<HTMLFormElement>(null)
  // The parts of the address of its database are for Norix, except when it is only one.
  const secrets = template.env.filter((entry) => entry.secret && (!entry.fromDatabase || entry.key === 'DATABASE_URL'))

  function onSubmit(event: FormEvent) {
    event.preventDefault()
    const values = new FormData(form.current!)
    const envOverrides: Record<string, string> = {}
    for (const { key } of secrets) {
      const value = String(values.get(`env:${key}`) ?? '').trim()
      if (value) envOverrides[key] = value
    }
    void run(async () => {
      const { workload } = await deployAppTemplate({
        templateId: template.id,
        projectId: target.projectId,
        environmentId: target.environmentId,
        workloadName: name.trim(),
        envOverrides,
      })
      navigate(`/projects/${target.projectId}/workloads/${workload.id}`)
    })
  }

  const field = (entry: AppTemplate['env'][number]) => (
    <Field key={entry.key}>
      <FieldLabel htmlFor={`template-${entry.key}`}>{entry.key}</FieldLabel>
      <Input id={`template-${entry.key}`} name={`env:${entry.key}`} type="password" autoComplete="off" required={entry.required} disabled={busy} />
      <p className="text-sm text-fg-dim">{t(entry.key === 'DATABASE_URL' ? 'create.databaseUrlHint' : entry.required ? 'create.secretHint' : 'create.optionalHint')}</p>
    </Field>
  )
  const optional = secrets.filter((entry) => !entry.required)

  return (
    <form ref={form} onSubmit={onSubmit}>
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="service-name">{t('ui.name')}</FieldLabel>
          <Input id="service-name" required value={name} onChange={(event) => setName(event.target.value)} autoComplete="off" disabled={busy} />
        </Field>
        {secrets.filter((entry) => entry.required).map(field)}
      </FieldGroup>
      {optional.length ? <MoreOptions>{optional.map(field)}</MoreOptions> : null}
      <FormEnd busy={busy} error={error} back={back} label={t('create.deploy')} disabled={!target.hasNode || !target.environmentId} />
    </form>
  )
}
