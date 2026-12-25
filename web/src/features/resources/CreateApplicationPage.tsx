import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { Loader2Icon } from 'lucide-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { PageHeader } from '../../shared/ui/PageHeader'
import { LayerCard } from '../../shared/ui/LayerCard'
import { FormSelect } from '../../shared/ui/FormSelect'
import { useLocale } from '../../shared/i18n'
import { MemoryField } from '../projects/components/MemoryField'
import { NodeField } from '../projects/components/NodeField'
import { nodeCanRunContainers } from '../../shared/lib/format'
import { listNodes } from '../nodes/services/nodes-api'
import {
  createWorkload,
  deployFromGit,
  listEnvironments,
  listProjects,
  parseVolumeMountsJson,
} from '../projects/services/projects-api'
import { EnvVarsEditor, envRowsToMap, type EnvRow } from '../projects/components/EnvVarsEditor'
import { PortMappingPreview } from '../projects/components/PortMappingPreview'
import { VolumeMountsEditor, volumeJsonToRows, volumeRowsToJson } from '../projects/components/VolumeMountsEditor'
import { shortId } from '../../shared/lib/format'

type SourceMode = 'image' | 'git' | 'compose'

function parseSource(raw: string | null): SourceMode {
  if (raw === 'git' || raw === 'compose') return raw
  return 'image'
}

/** Full-page create flow (Coolify: Configure → dedicated page, not a modal). */
export function CreateApplicationPage() {
  const { t } = useLocale()
  const { projectId = '' } = useParams()
  const [searchParams] = useSearchParams()
  const navigate = useNavigate()
  const source = parseSource(searchParams.get('source'))

  const [projectName, setProjectName] = useState('')
  const [environmentId, setEnvironmentId] = useState('')
  const [environments, setEnvironments] = useState<{ id: string; name: string }[]>([])
  const [hasOnlineNode, setHasOnlineNode] = useState(false)
  const [creating, setCreating] = useState(false)
  const [nodeId, setNodeId] = useState('')
  const [error, setError] = useState('')
  const [envRows, setEnvRows] = useState<EnvRow[]>([])
  const [volumesJson, setVolumesJson] = useState('[]')
  const [image, setImage] = useState('')
  const [gitUrl, setGitUrl] = useState('')
  const [strategy, setStrategy] = useState('spread')
  const [containerPort, setContainerPort] = useState(80)
  const [hostPort, setHostPort] = useState(0)

  useEffect(() => {
    let cancelled = false
    void (async () => {
      try {
        const [projects, envs, nodes] = await Promise.all([
          listProjects(),
          listEnvironments(projectId),
          listNodes(),
        ])
        if (cancelled) return
        setProjectName(projects.find((p) => p.id === projectId)?.name || '')
        setEnvironments(envs.map((e) => ({ id: e.id, name: e.name })))
        const preferred = envs.find((e) => e.name === 'production') ?? envs[0]
        setEnvironmentId(preferred?.id || '')
        setHasOnlineNode(nodes.some((n) => nodeCanRunContainers(n)))
      } catch (cause) {
        if (!cancelled) setError(cause instanceof Error ? cause.message : t('error.generic'))
      }
    })()
    return () => {
      cancelled = true
    }
  }, [projectId, t])

  async function onCreateImage(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!environmentId) return
    setCreating(true)
    setError('')
    const form = new FormData(event.currentTarget)
    try {
      const created = await createWorkload({
        projectId,
        environmentId,
        name: String(form.get('name') ?? ''),
        imageOrSource: String(form.get('image') ?? image),
        containerPort: Number(form.get('port') || containerPort || 80),
        memoryLimitMb: Number(form.get('memory')) || undefined,
        preferredNodeId: nodeId,
        preferredHostPort: Number(form.get('hostPort') || hostPort || 0),
        replicaCount: Math.max(1, Number(form.get('replicas') || 1)),
        scheduleStrategy: String(form.get('strategy') || strategy),
        preferredZone: String(form.get('zone') || 'default'),
        requireKvm: form.get('requireKvm') === 'on',
        envVars: envRowsToMap(envRows),
        volumeMounts: parseVolumeMountsJson(volumesJson),
      })
      navigate(`/projects/${projectId}/workloads/${created.id}`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('error.generic'))
    } finally {
      setCreating(false)
    }
  }

  async function onCreateGit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!environmentId) return
    setCreating(true)
    setError('')
    const form = new FormData(event.currentTarget)
    const dockerfilePath = String(form.get('dockerfile') || 'Dockerfile')
    const port = Number(form.get('port') || 80)
    try {
      const workload = await createWorkload({
        projectId,
        environmentId,
        name: String(form.get('name') ?? ''),
        sourceKind: 'git',
        gitUrl: String(form.get('gitUrl') ?? gitUrl),
        gitRef: String(form.get('gitRef') || 'main'),
        dockerfilePath,
        containerPort: port,
        memoryLimitMb: Number(form.get('memory')) || undefined,
        preferredNodeId: nodeId,
        preferredHostPort: Number(form.get('hostPort') || 0),
        envVars: envRowsToMap(envRows),
      })
      const build = await deployFromGit({
        workloadId: workload.id,
        gitUrl: workload.gitUrl,
        gitRef: workload.gitRef || 'main',
        dockerfilePath: workload.dockerfilePath || dockerfilePath,
        containerPort: workload.containerPort || port,
      })
      void build
      navigate(`/projects/${projectId}/workloads/${workload.id}/logs`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('error.generic'))
    } finally {
      setCreating(false)
    }
  }

  if (source === 'compose') {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader
          title={t('resources.choose.compose')}
          description={t('resources.choose.composeDesc')}
          actions={
            <Button type="button" variant="outline" size="sm" onClick={() => navigate(`/projects/${projectId}`)}>
              {t('resources.create.cancel')}
            </Button>
          }
        />
        <Alert>
          <AlertDescription>
            {t('projectDetail.composeStack')} — {t('resources.choose.backProject')}:{' '}
            <Link className="text-brand-text underline" to={`/projects/${projectId}?compose=1`}>
              {projectName || shortId(projectId, 8)}
            </Link>
          </AlertDescription>
        </Alert>
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t('resources.create.appTitle')}
        description={t('resources.create.appSummary')}
        actions={
          <Button type="button" variant="outline" size="sm" onClick={() => navigate(`/projects/${projectId}/new`)}>
            {t('resources.create.cancel')}
          </Button>
        }
      />

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <LayerCard title={projectName || t('resources.create.appTitle')}>
        <FieldGroup>
          <Field>
            <FieldLabel htmlFor="create-env">{t('appTemplates.environment')}</FieldLabel>
            <FormSelect
              id="create-env"
              value={environmentId}
              onValueChange={setEnvironmentId}
              disabled={creating || environments.length === 0}
              options={environments.map((env) => ({ value: env.id, label: env.name }))}
            />
          </Field>
        </FieldGroup>
      </LayerCard>

      {source === 'image' ? (
        <LayerCard title={t('resources.choose.image')} description={t('resources.choose.imageDesc')}>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreateImage(event)}>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="workload-name">Name</FieldLabel>
                <Input id="workload-name" name="name" required placeholder="web" disabled={creating} />
              </Field>
              <Field>
                <FieldLabel htmlFor="workload-image">Image</FieldLabel>
                <Input
                  id="workload-image"
                  name="image"
                  required
                  placeholder="nginx:alpine"
                  disabled={creating}
                  value={image}
                  onChange={(event) => setImage(event.target.value)}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="workload-port">Container port</FieldLabel>
                <Input
                  id="workload-port"
                  name="port"
                  type="number"
                  value={containerPort}
                  onChange={(event) => setContainerPort(Number(event.target.value || 80))}
                  disabled={creating}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="workload-host-port">Host port (optional)</FieldLabel>
                <Input
                  id="workload-host-port"
                  name="hostPort"
                  type="number"
                  value={hostPort || ''}
                  onChange={(event) => setHostPort(Number(event.target.value || 0))}
                  disabled={creating}
                />
              </Field>
              <MemoryField id="workload-memory" disabled={creating} />
              <NodeField id="workload-node" value={nodeId} onChange={setNodeId} disabled={creating} />
              <Field>
                <FieldLabel htmlFor="workload-replicas">Replicas</FieldLabel>
                <Input id="workload-replicas" name="replicas" type="number" defaultValue={1} min={1} max={32} disabled={creating} />
              </Field>
              <Field>
                <FieldLabel htmlFor="workload-strategy">Strategy</FieldLabel>
                <FormSelect
                  id="workload-strategy"
                  name="strategy"
                  formValue
                  value={strategy}
                  onValueChange={setStrategy}
                  disabled={creating}
                  options={[
                    { value: 'spread', label: 'spread' },
                    { value: 'binpack', label: 'binpack' },
                  ]}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="workload-zone">Zone</FieldLabel>
                <Input id="workload-zone" name="zone" defaultValue="default" disabled={creating} />
              </Field>
              <VolumeMountsEditor
                idPrefix="create-vol"
                rows={volumeJsonToRows(volumesJson)}
                onChange={(rows) => setVolumesJson(volumeRowsToJson(rows))}
                disabled={creating}
              />
              <PortMappingPreview containerPort={containerPort} hostPort={hostPort} />
            </FieldGroup>
            <EnvVarsEditor
              idPrefix="create-image-env"
              rows={envRows}
              onChange={setEnvRows}
              hint="Stored encrypted at rest. Values are never shown again after save."
            />
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant="outline" disabled={creating} onClick={() => navigate(`/projects/${projectId}/new`)}>
                {t('resources.create.cancel')}
              </Button>
              <Button type="submit" disabled={creating || !environmentId}>
                {creating ? <Loader2Icon className="animate-spin" data-icon="inline-start" /> : null}
                {creating ? t('resources.create.creating') : t('resources.create.submit')}
              </Button>
            </div>
          </form>
        </LayerCard>
      ) : (
        <LayerCard title={t('resources.choose.publicGit')} description={t('resources.choose.publicGitDesc')}>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreateGit(event)}>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="git-name">Name</FieldLabel>
                <Input id="git-name" name="name" required placeholder="hello-go" disabled={creating} />
              </Field>
              <Field>
                <FieldLabel htmlFor="git-url">Git URL</FieldLabel>
                <Input
                  id="git-url"
                  name="gitUrl"
                  required
                  placeholder="https://github.com/org/repo.git"
                  disabled={creating}
                  value={gitUrl}
                  onChange={(event) => setGitUrl(event.target.value)}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="git-ref">Ref</FieldLabel>
                <Input id="git-ref" name="gitRef" defaultValue="main" disabled={creating} />
              </Field>
              <Field>
                <FieldLabel htmlFor="git-dockerfile">Dockerfile / compose</FieldLabel>
                <Input
                  id="git-dockerfile"
                  name="dockerfile"
                  defaultValue={searchParams.get('dockerfile') ? 'Dockerfile' : 'Dockerfile'}
                  disabled={creating}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="git-port">Container port</FieldLabel>
                <Input id="git-port" name="port" type="number" defaultValue={80} disabled={creating} />
              </Field>
              <Field>
                <FieldLabel htmlFor="git-host-port">Host port (optional)</FieldLabel>
                <Input id="git-host-port" name="hostPort" type="number" disabled={creating} />
              </Field>
              <MemoryField id="git-memory" disabled={creating} />
              <NodeField id="git-node" value={nodeId} onChange={setNodeId} disabled={creating} />
            </FieldGroup>
            <EnvVarsEditor
              idPrefix="create-git-env"
              rows={envRows}
              onChange={setEnvRows}
              hint="Stored encrypted at rest. Values are never shown again after save."
            />
            {!hasOnlineNode ? (
              <p className="text-[13px] text-fg-faint">{t('projectDetail.newApp.needAgent')}</p>
            ) : null}
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant="outline" disabled={creating} onClick={() => navigate(`/projects/${projectId}/new`)}>
                {t('resources.create.cancel')}
              </Button>
              <Button type="submit" disabled={creating || !environmentId || !hasOnlineNode}>
                {creating ? <Loader2Icon className="animate-spin" data-icon="inline-start" /> : null}
                {creating ? t('resources.create.building') : t('resources.create.buildDeploy')}
              </Button>
            </div>
          </form>
        </LayerCard>
      )}
    </div>
  )
}
