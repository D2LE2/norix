import { useCallback, useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Boxes } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { useLocale } from '../../../shared/i18n'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { isRemoving } from '../../projects/lib/removal'
import { listProjects, listWorkloads } from '../../projects/services/projects-api'
import { DomainForm } from './DomainForm'

type App = { id: string; name: string; project: string }

export function NewDomainPage() {
  const { t, apiError } = useLocale()
  const [params] = useSearchParams()
  const [apps, setApps] = useState<App[] | null>(null)
  const [appId, setAppId] = useState(params.get('app') ?? '')
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    try {
      const projects = await listProjects()
      const lists = await Promise.all(projects.map(async (project) =>
        (await listWorkloads(project.id)).filter((app) => !isRemoving(app.status)).map((app) => ({ id: app.id, name: app.name, project: project.name })),
      ))
      const all = lists.flat()
      setApps(all)
      setAppId((current) => (all.some((app) => app.id === current) ? current : (all[0]?.id ?? '')))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useEffect(() => {
    const first = window.setTimeout(() => void load())
    return () => window.clearTimeout(first)
  }, [load])

  return (
    <section className="flex max-w-3xl flex-col gap-6">
      <header>
        <h1 className="nx-title">{t('app.domains.add')}</h1>
        <p className="text-sm text-fg-dim">{t('app.domains.hint')}</p>
      </header>
      {error ? <ErrorState what={t('nav.domains')} message={error} onRetry={() => void load()} /> : null}
      {!apps ? (
        error ? null : <LoadingRows rows={2} columns={1} />
      ) : apps.length ? (
        <LayerCard>
          <DomainForm appId={appId} cancel={<Button asChild variant="outline"><Link to="/domains">{t('ui.cancel')}</Link></Button>}>
            <Field>
              <FieldLabel htmlFor="domain-app">{t('domains.field.workload')}</FieldLabel>
              <FormSelect id="domain-app" value={appId} onValueChange={setAppId} options={apps.map((app) => ({ value: app.id, label: `${app.name} (${app.project})` }))} />
            </Field>
          </DomainForm>
        </LayerCard>
      ) : (
        <ResourceEmpty framed icon={<Boxes />} title={t('domains.noApps')} description={t('domains.noAppsHint')} actionLabel={t('nav.projects')} actionHref="/projects" />
      )}
    </section>
  )
}
