import '../../../shared/i18n/sandboxes'
import { useCallback, useState, type FormEvent } from 'react'
import { Boxes } from 'lucide-react'
import { Navigate, useNavigate, useParams } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { SandboxPool, SandboxTemplate } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { relativeAge } from '../../../shared/lib/format'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { LogViewer } from '../../../shared/ui/LogViewer'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { Back } from '../../outside/components/parts'
import { listProjects } from '../../projects/services/projects-api'
import { baseName, groupTemplates, templateState } from '../lib/saved'
import { deleteTemplate, getTemplate, listPools, listTemplates, setPool } from '../services/sandboxes-api'
import { useSend } from './SandboxCopies'
import { useRole } from './SandboxTabs'
import { TemplateForm } from './TemplateForm'

const LIST = '/sandboxes/saved'
const SIZES = ['0', '1', '2', '3', '4', '5']
type Data = { all: SandboxTemplate[]; newest?: SandboxTemplate; pools: SandboxPool[]; projects: Project[] }

/** One template: how its last version was prepared, with the output as it comes (#451). */
export function TemplatePage() {
  const { projectId = '', name = '' } = useParams()
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const { isAdmin } = useRole()
  const [data, setData] = useState<Data | null>(null)
  const [error, setError] = useState('')
  const [dialog, setDialog] = useState<'change' | 'delete' | ''>('')

  const refresh = useCallback(async () => {
    try {
      const [all, pools, projects] = await Promise.all([listTemplates(), listPools(), listProjects()])
      const found = groupTemplates(all).find((item) => item.key === `${projectId}/${name}`)
      setData({ all, pools, projects, newest: found && await getTemplate(found.newest.id) })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [projectId, name, apiError])
  useRefresh(refresh, data?.newest?.state === 'building' ? 2000 : 10_000)

  if (!isAdmin) return <Navigate to="/sandboxes" replace />
  const failure = error ? <ErrorState what={t('saved.templates')} message={error} onRetry={() => void refresh()} /> : null
  const newest = data?.newest
  if (!newest) {
    return (
      <section className="flex flex-col gap-6">
        <Back to={LIST} label={t('sandboxes.tab.saved')} />
        <h1 className="sr-only">{name}</h1>
        {failure}
        {data ? <ResourceEmpty framed icon={<Boxes />} title={t('template.missing')} description={t('template.missingHint')} actionLabel={t('template.see')} actionHref={LIST} /> : error ? null : <LoadingRows rows={3} columns={3} />}
      </section>
    )
  }

  const { versions, usable } = groupTemplates(data.all).find((item) => item.key === `${projectId}/${name}`) ?? { versions: [newest], usable: undefined }
  const state = templateState(t, newest)
  const building = newest.state === 'building'
  const about = [t('template.about', { base: baseName(t, newest.base) }), newest.tier ? t(`sandboxes.tier.${newest.tier}` as MessageKey) : '', t('saved.version', { n: newest.version })].filter(Boolean).join(' · ')

  return (
    <section className="flex flex-col gap-6">
      <Back to={LIST} label={t('sandboxes.tab.saved')} />
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h1 className="nx-title [overflow-wrap:anywhere]">{newest.name}</h1>
          <div className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-fg-dim">
            <StatusBadge live tone={state.tone} label={state.label} />
            <span className="[overflow-wrap:anywhere]">{about}</span>
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          {usable ? <Button type="button" onClick={() => navigate('/sandboxes', { state: { from: { projectId, value: `t:${name}` } } })}>{t('saved.use')}</Button> : null}
          <Button type="button" variant="outline" disabled={building} onClick={() => setDialog('change')}>{t('template.change')}</Button>
          <Button type="button" variant="destructive" onClick={() => setDialog('delete')}>{t('common.delete')}</Button>
        </div>
      </header>
      {failure}
      {newest.state === 'failed' ? (
        <section role="alert" className="rounded-2xl bg-err-wash px-(--nx-pad) py-4 text-sm">
          <h2 className="mb-1 text-base font-[650]">{t('template.failedTitle')}</h2>
          <p className="max-w-[70ch] text-fg-dim [overflow-wrap:anywhere]">{[apiError(newest.message).replace(/([^.])$/, '$1.'), usable ? t('template.failedStill', { n: usable.version }) : '', t('template.failedHint')].filter(Boolean).join(' ')}</p>
        </section>
      ) : null}
      <LayerCard title={t('template.output')}>
        <LogViewer text={newest.log} label={t('template.output')} emptyMessage={t('template.outputNone')} />
      </LayerCard>
      <LayerCard title={t('template.stepsTitle')}>
        {newest.steps.length ? (
          <ol className="flex list-decimal flex-col gap-2 pl-6 text-sm">
            {newest.steps.map((step, index) => <li key={index}><code className="nx-mono [overflow-wrap:anywhere]">{step}</code></li>)}
          </ol>
        ) : <p className="text-sm text-fg-dim">{t('template.stepsNone')}</p>}
        {newest.startCommand ? <p className="mt-4 text-sm text-fg-dim [overflow-wrap:anywhere]">{t('template.startsWith', { command: newest.startCommand })}</p> : null}
      </LayerCard>
      <LayerCard flush title={t('template.versions')}>
        <table className="nx-table nx-table--stack">
          <thead><tr><th scope="col">{t('template.version')}</th><th scope="col">{t('ui.state')}</th><th scope="col">{t('template.when')}</th></tr></thead>
          <tbody>
            {versions.map((item) => {
              const at = new Date(Number(item.createdAt) * 1000)
              const its = templateState(t, item.id === newest.id ? newest : item)
              return (
                <tr key={item.id}>
                  <td className="nx-cell-primary">{item.version}</td>
                  <td data-label={t('ui.state')}><StatusBadge tone={its.tone} label={its.label} /></td>
                  <td data-label={t('template.when')}><time dateTime={at.toISOString()} title={at.toLocaleString()}>{relativeAge(t, at.toISOString())}</time></td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </LayerCard>
      {usable ? <Ready template={usable} pool={data.pools.find((item) => item.projectId === projectId && item.template === name)} onSaved={refresh} /> : null}

      <Dialog open={dialog === 'change'} onOpenChange={() => setDialog('')}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
          {dialog === 'change' ? <TemplateForm projects={data.projects} templates={data.all} from={newest} onClose={() => setDialog('')} onDone={() => { setDialog(''); void refresh() }} /> : null}
        </DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={dialog === 'delete'}
        onOpenChange={() => setDialog('')}
        title={t('saved.deleteTitle', { name })}
        description={t('saved.templateBody')}
        actionLabel={t('common.delete')}
        onConfirm={() => deleteTemplate(projectId, name)}
        success={t('saved.deleted', { name })}
        onDone={() => navigate(LIST)}
      />
    </section>
  )
}

/** Sandboxes that are started before somebody asks for them. */
function Ready({ template, pool, onSaved }: { template: SandboxTemplate; pool?: SandboxPool; onSaved: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const { busy, error, send, done } = useSend()
  const now = String(pool?.size ?? 0)
  const [chosen, setChosen] = useState('')
  const size = chosen || now

  function submit(event: FormEvent) {
    event.preventDefault()
    void send(async () => {
      await setPool(template.projectId, template.name, Number(size))
      await onSaved()
      setChosen('')
      done()
    })
  }
  return (
    <LayerCard title={t('template.pool')} description={t('template.poolHint')}>
      <form className="flex flex-col gap-4" onSubmit={submit}>
        <FormField label={t('template.poolCount')} help={t('template.poolEach', { mb: template.memoryMb })} className="max-w-xs">
          {(field) => <FormSelect id={field.id} className="w-full" value={size} onValueChange={setChosen} disabled={busy} options={(SIZES.includes(now) ? SIZES : [...SIZES, now]).map((value) => ({ value, label: value === '0' ? t('template.poolNone') : value }))} />}
        </FormField>
        {pool?.size ? <p className="text-sm text-fg-dim" role="status">{t('template.poolNow', { ready: pool.ready, size: pool.size })}{pool.message && pool.ready < pool.size ? ` ${apiError(pool.message)}` : ''}</p> : null}
        {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
        <Button type="submit" variant="outline" className="self-start" disabled={busy || size === now}>{t('template.poolSave')}</Button>
      </form>
    </LayerCard>
  )
}
