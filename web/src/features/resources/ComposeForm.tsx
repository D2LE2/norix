import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { ComposeServiceSpec } from '../../gen/v1/workload_pb'
import { useLocale } from '../../shared/i18n'
import { parseDomainLines, parseServiceList, parseVariableLines } from '../projects/services/compose-stack-form'
import { analyzeComposeFromGit, createComposeStack, deployComposeStack, type ComposeStackSettings } from '../projects/services/projects-api'
import { baseName } from './catalog'
import { FormEnd, MoreOptions, useCreate, type Target } from './ConfigureResourcePage'

type Source = { name: string; gitUrl: string; gitRef: string; composePath: string }
const AREA = 'w-full rounded-lg border border-input bg-transparent px-3 py-2 text-base'

/** A Compose file of a repository. It was a dialog of the project page (#458). */
export function ComposeForm({ target, back }: { target: Target; back: string }) {
  const { projectId, environmentId } = target
  const { t } = useLocale()
  const navigate = useNavigate()
  const { busy, error, run } = useCreate()
  const [url, setUrl] = useState('')
  const [typedName, setTypedName] = useState<string | null>(null)
  const [source, setSource] = useState<Source | null>(null)
  const [settings, setSettings] = useState<ComposeStackSettings>({})
  const [services, setServices] = useState<ComposeServiceSpec[]>([])
  const name = typedName ?? baseName(url)

  const deploy = async (from: Source, options: ComposeStackSettings) => {
    const made = await createComposeStack({ projectId, environmentId, ...from, ...options })
    toast.success(t('compose.queued', { name: from.name }))
    navigate(made ? `/projects/${projectId}/compose/${made.id}` : `/projects/${projectId}`)
  }

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const look = ((event.nativeEvent as SubmitEvent).submitter as HTMLButtonElement | null)?.value === 'look'
    void run(async () => {
      const from = { name: name.trim(), gitUrl: url.trim(), gitRef: String(form.get('gitRef') || 'main'), composePath: String(form.get('composePath') || 'docker-compose.yml') }
      const options = {
        publicServices: parseServiceList(String(form.get('publicServices') ?? '')),
        domains: parseDomainLines(String(form.get('domains') ?? '')),
        variables: parseVariableLines(String(form.get('variables') ?? ''), true),
      }
      if (!look) return deploy(from, options)
      const result = await analyzeComposeFromGit(from)
      setSource({ ...from, composePath: result.composeFile || from.composePath })
      setSettings(options)
      setServices(result.services.map((service) => ({ ...service })))
    })
  }

  const change = (index: number, patch: Partial<ComposeServiceSpec>) =>
    setServices((before) => before.map((service, i) => (i === index ? { ...service, ...patch } : service)))

  return (
    <>
      {/* It stays on the page behind the services, so that nothing written is lost. */}
      <form onSubmit={onSubmit} hidden={!!source}>
        <FieldGroup>
          <Field>
            <FieldLabel htmlFor="compose-url">{t('create.repository')}</FieldLabel>
            <Input id="compose-url" required placeholder="https://github.com/org/repo.git" value={url} onChange={(event) => setUrl(event.target.value)} autoComplete="off" spellCheck={false} disabled={busy} />
            <p className="text-sm text-fg-dim">{t('compose.help')}</p>
          </Field>
          <Field>
            <FieldLabel htmlFor="compose-name">{t('ui.name')}</FieldLabel>
            <Input id="compose-name" required value={name} onChange={(event) => setTypedName(event.target.value)} autoComplete="off" disabled={busy} />
          </Field>
          <div className="grid gap-6 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="compose-ref">{t('ui.gitRef')}</FieldLabel>
              <Input id="compose-ref" name="gitRef" defaultValue="main" disabled={busy} />
            </Field>
            <Field>
              <FieldLabel htmlFor="compose-path">{t('compose.file')}</FieldLabel>
              <Input id="compose-path" name="composePath" defaultValue="docker-compose.yml" disabled={busy} />
            </Field>
          </div>
        </FieldGroup>
        <MoreOptions>
          <Field>
            <FieldLabel htmlFor="compose-public">{t('compose.publicOptional')}</FieldLabel>
            <Input id="compose-public" name="publicServices" placeholder="web" disabled={busy} />
          </Field>
          <Field>
            <FieldLabel htmlFor="compose-domains">{t('compose.domainsOptional')}</FieldLabel>
            <textarea id="compose-domains" name="domains" rows={2} placeholder="web=app.example.com" className={AREA} disabled={busy} />
          </Field>
          <Field>
            <FieldLabel htmlFor="compose-variables">{t('compose.variablesOptional')}</FieldLabel>
            <textarea id="compose-variables" name="variables" rows={3} placeholder="DATABASE_PASSWORD=change-me" className={AREA} disabled={busy} />
          </Field>
          <Button type="submit" variant="outline" value="look" disabled={busy} className="self-start">
            {t('compose.analyze')}
          </Button>
        </MoreOptions>
        <FormEnd busy={busy} error={source ? '' : error} back={back} label={t('create.deploy')} />
      </form>

      {source ? (
        <form onSubmit={(event) => { event.preventDefault(); void run(() => deploy(source, settings)) }}>
          <h2 className="text-base font-[650] text-fg">{t('compose.servicesTitle', { file: source.composePath })}</h2>
          <p className="mt-1 text-sm text-fg-dim">{t('compose.splitHelp')}</p>
          <div className="@container mt-4 overflow-x-auto rounded-lg border border-[var(--nx-divider)]">
            <table className="nx-table nx-table--stack">
              <thead>
                <tr>
                  {(['compose.use', 'compose.service', 'compose.source', 'compose.depends', 'compose.open', 'ports.host', 'ports.container'] as const).map((key) => (
                    <th key={key} scope="col">{t(key)}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {services.map((service, index) => {
                  const label = (key: 'compose.use' | 'compose.open' | 'ports.host' | 'ports.container') => `${t(key)}: ${service.name}`
                  return (
                    <tr key={service.name}>
                      <td data-label={t('compose.use')}>
                        <input type="checkbox" className="size-5" aria-label={label('compose.use')} checked={service.enabled} onChange={(event) => change(index, { enabled: event.target.checked })} />
                      </td>
                      <td data-label={t('compose.service')}><strong>{service.name}</strong></td>
                      <td data-label={t('compose.source')} className="[overflow-wrap:anywhere]">
                        {service.hasBuild ? `${service.buildContext || '.'}/${service.dockerfile || 'Dockerfile'}` : service.image || '—'}
                      </td>
                      <td data-label={t('compose.depends')}>{service.dependsOn.join(', ') || '—'}</td>
                      <td data-label={t('compose.open')}>
                        <input type="checkbox" className="size-5" aria-label={label('compose.open')} checked={service.exposePublic} onChange={(event) => change(index, { exposePublic: event.target.checked })} />
                      </td>
                      <td data-label={t('ports.host')}>
                        <Input className="w-24" type="number" min={0} aria-label={label('ports.host')} value={service.hostPort || ''} disabled={!service.exposePublic} onChange={(event) => change(index, { hostPort: Number(event.target.value || 0) })} />
                      </td>
                      <td data-label={t('ports.container')}>
                        <Input className="w-24" type="number" min={1} aria-label={label('ports.container')} value={service.containerPort || 80} onChange={(event) => change(index, { containerPort: Number(event.target.value || 80) })} />
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
          {error ? <p role="alert" className="mt-4 text-sm text-err">{error}</p> : null}
          <div className="mt-6 flex flex-wrap gap-2">
            <Button type="submit" size="lg" disabled={busy}>{t('compose.deploy')}</Button>
            <Button
              type="button"
              size="lg"
              variant="outline"
              disabled={busy || !services.some((service) => service.enabled)}
              onClick={() => void run(async () => {
                const { workloads } = await deployComposeStack({ projectId, environmentId, stackName: source.name, gitUrl: source.gitUrl, gitRef: source.gitRef, composePath: source.composePath, services })
                toast.success(t('compose.splitDone', { count: workloads.length }))
                navigate(`/projects/${projectId}`)
              })}
            >
              {t('compose.split')}
            </Button>
            <Button type="button" variant="outline" disabled={busy} onClick={() => setSource(null)}>{t('common.back')}</Button>
          </div>
        </form>
      ) : null}
    </>
  )
}
