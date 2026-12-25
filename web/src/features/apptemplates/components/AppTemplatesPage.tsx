import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { LayoutTemplate, Loader2Icon, Rocket, Search } from 'lucide-react'
import { cn } from 'cn'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import type { AppTemplate, Environment, Project } from '../../../gen/v1/workload_pb'
import {
  deployAppTemplate,
  listAppTemplates,
  listEnvironments,
  listProjects,
} from '../../projects/services/projects-api'
import { ENV_MASK } from '../../projects/components/EnvVarsEditor'
import { useLocale } from '../../../shared/i18n'

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

export function AppTemplatesPage() {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [templates, setTemplates] = useState<AppTemplate[]>([])
  const [projects, setProjects] = useState<Project[]>([])
  const [environments, setEnvironments] = useState<Environment[]>([])
  const [projectId, setProjectId] = useState('')
  const [environmentId, setEnvironmentId] = useState('')
  const [query, setQuery] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [deployTarget, setDeployTarget] = useState<AppTemplate | null>(null)
  const [workloadName, setWorkloadName] = useState('')
  const [secretValues, setSecretValues] = useState<Record<string, string>>({})

  useEffect(() => {
    void (async () => {
      try {
        const [tpls, projs] = await Promise.all([listAppTemplates(), listProjects()])
        setTemplates(tpls)
        setProjects(projs)
        if (projs[0]) setProjectId(projs[0].id)
      } catch (cause) {
        setError(cause instanceof Error ? apiError(cause.message) : t('appTemplates.loadFailed'))
      } finally {
        setLoading(false)
      }
    })()
  }, [])

  useEffect(() => {
    if (!projectId) {
      setEnvironments([])
      setEnvironmentId('')
      return
    }
    void listEnvironments(projectId)
      .then((items) => {
        setEnvironments(items)
        if (items[0] && !items.some((e) => e.id === environmentId)) {
          setEnvironmentId(items[0].id)
        }
      })
      .catch(() => {
        setEnvironments([])
      })
  }, [projectId])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return templates
    return templates.filter(
      (tpl) =>
        tpl.name.toLowerCase().includes(q) ||
        tpl.id.toLowerCase().includes(q) ||
        tpl.category.toLowerCase().includes(q),
    )
  }, [templates, query])

  function openDeploy(tpl: AppTemplate) {
    setDeployTarget(tpl)
    setWorkloadName(tpl.defaultWorkloadName || tpl.id)
    const secrets: Record<string, string> = {}
    for (const entry of tpl.env) {
      if (entry.secret && entry.value !== ENV_MASK) {
        secrets[entry.key] = entry.value
      } else if (entry.secret) {
        secrets[entry.key] = ''
      }
    }
    setSecretValues(secrets)
    setError('')
    setNotice('')
  }

  async function onDeploy(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!deployTarget || !projectId || !environmentId) return
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const envOverrides: Record<string, string> = {}
      for (const [key, value] of Object.entries(secretValues)) {
        if (value.trim() !== '') envOverrides[key] = value.trim()
      }
      const result = await deployAppTemplate({
        templateId: deployTarget.id,
        projectId,
        environmentId,
        workloadName: workloadName.trim(),
        envOverrides,
      })
      setDeployTarget(null)
      const portHint = result.hostPort ? ` (${result.deployStatus || 'deployed'} → :${result.hostPort})` : ''
      setNotice(`${t('appTemplates.deployQueued')}${portHint}`)
      navigate(`/projects/${projectId}/workloads/${result.workload.id}`)
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('appTemplates.deployFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">{t('appTemplates.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('appTemplates.subtitle')}</p>
        </div>
        <ProjectTargetSelectors
          projects={projects}
          projectId={projectId}
          environmentId={environmentId}
          environments={environments}
          onProjectChange={setProjectId}
          onEnvironmentChange={setEnvironmentId}
          disabled={loading || projects.length === 0}
          t={t}
        />
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? (
        <p className="text-sm text-muted-foreground" role="status">
          {notice}
        </p>
      ) : null}

      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <label className="relative flex w-full max-w-sm items-center">
          <Search className="pointer-events-none absolute left-2.5 size-4 text-muted-foreground" aria-hidden />
          <Input
            className="pl-8"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={t('appTemplates.search')}
            disabled={loading}
          />
        </label>
        <p className="text-sm text-muted-foreground">{t('appTemplates.mvpHint')}</p>
      </div>

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {loading
          ? [1, 2, 3].map((n) => (
              <Card key={n}>
                <CardHeader>
                  <Skeleton className="h-6 w-32" />
                  <Skeleton className="h-4 w-full" />
                </CardHeader>
              </Card>
            ))
          : filtered.map((tpl) => (
              <Card key={tpl.id} className="flex flex-col">
                <CardHeader>
                  <div className="flex items-start justify-between gap-2">
                    <CardTitle className="text-lg">{tpl.name}</CardTitle>
                    <Badge variant="secondary">{tpl.category || 'app'}</Badge>
                  </div>
                  <CardDescription>{tpl.description}</CardDescription>
                </CardHeader>
                <CardContent className="flex flex-col gap-2 text-sm text-muted-foreground">
                  <p>
                    <span className="font-medium text-foreground">{t('appTemplates.image')}:</span> {tpl.image}
                  </p>
                  <p>
                    <span className="font-medium text-foreground">{t('appTemplates.port')}:</span> {tpl.containerPort}
                  </p>
                  {tpl.notes ? <p className="text-xs whitespace-pre-wrap">{tpl.notes}</p> : null}
                </CardContent>
                <CardFooter className="mt-auto">
                  <Button
                    type="button"
                    className="w-full"
                    disabled={!projectId || !environmentId}
                    onClick={() => openDeploy(tpl)}
                  >
                    <Rocket data-icon="inline-start" />
                    {t('appTemplates.deploy')}
                  </Button>
                </CardFooter>
              </Card>
            ))}
      </div>

      {!loading && filtered.length === 0 ? (
        <Card>
          <CardContent className="flex flex-col items-center gap-2 py-10 text-center text-muted-foreground">
            <LayoutTemplate className="size-10 opacity-50" aria-hidden />
            <p>{t('appTemplates.empty')}</p>
          </CardContent>
        </Card>
      ) : null}

      <Dialog open={deployTarget !== null} onOpenChange={(open) => !open && setDeployTarget(null)}>
        <DialogContent>
          <form onSubmit={(e) => void onDeploy(e)}>
            <DialogHeader>
              <DialogTitle>{t('appTemplates.deployTitle', { name: deployTarget?.name ?? '' })}</DialogTitle>
              <DialogDescription>{t('appTemplates.deployDesc')}</DialogDescription>
            </DialogHeader>
            <FieldGroup className="py-4">
              <Field>
                <FieldLabel>{t('appTemplates.workloadName')}</FieldLabel>
                <Input value={workloadName} onChange={(e) => setWorkloadName(e.target.value)} required />
              </Field>
              {(deployTarget?.env ?? []).filter((entry) => entry.secret).map((entry) => (
                <Field key={entry.key}>
                  <FieldLabel htmlFor={`template-${entry.key}`}>{entry.key}</FieldLabel>
                  <Input
                    id={`template-${entry.key}`}
                    type="password"
                    autoComplete="off"
                    required={entry.required}
                    value={secretValues[entry.key] ?? ''}
                    onChange={(e) => setSecretValues((prev) => ({ ...prev, [entry.key]: e.target.value }))}
                    placeholder={t(entry.required ? 'appTemplates.secretPlaceholder' : 'appTemplates.optionalPlaceholder')}
                  />
                  {entry.description ? <FieldDescription>{entry.description}</FieldDescription> : null}
                </Field>
              ))}
            </FieldGroup>
            {error ? (
              <Alert variant="destructive" className="mb-4">
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            ) : null}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setDeployTarget(null)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={busy || !environmentId}>
                {busy ? <Loader2Icon className="animate-spin" data-icon="inline-start" /> : null}
                {t('appTemplates.deployConfirm')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  )
}

function ProjectTargetSelectors({
  projects,
  projectId,
  environmentId,
  environments,
  onProjectChange,
  onEnvironmentChange,
  disabled,
  t,
}: {
  projects: Project[]
  projectId: string
  environmentId: string
  environments: Environment[]
  onProjectChange: (id: string) => void
  onEnvironmentChange: (id: string) => void
  disabled: boolean
  t: (key: 'appTemplates.project' | 'appTemplates.environment') => string
}) {
  return (
    <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
      <select
        aria-label={t('appTemplates.project')}
        className={cn(selectClass, 'sm:w-44')}
        value={projectId}
        disabled={disabled}
        onChange={(e) => onProjectChange(e.target.value)}
      >
        {projects.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </select>
      <select
        aria-label={t('appTemplates.environment')}
        className={cn(selectClass, 'sm:w-40')}
        value={environmentId}
        disabled={disabled || environments.length === 0}
        onChange={(e) => onEnvironmentChange(e.target.value)}
      >
        {environments.map((env) => (
          <option key={env.id} value={env.id}>
            {env.name}
          </option>
        ))}
      </select>
    </div>
  )
}