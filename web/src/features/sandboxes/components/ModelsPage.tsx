import { useCallback, useState } from 'react'
import { BrainCircuit, Plus } from 'lucide-react'
import { Link, useNavigate } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { SandboxModel, SandboxModelBudget } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { listProjects } from '../../projects/services/projects-api'
import { allTokens, dollars, modelState, nearest, percent, short, usedOf, whose } from '../lib/models'
import { listModels } from '../services/sandboxes-api'
import { ConnectForm } from './ModelFields'
import { SandboxTabs, useRole } from './SandboxTabs'

/** The bar says it with words too: who does not see its color reads the number. */
export function BudgetBar({ budget, project }: { budget: SandboxModelBudget; project: (id: string) => string }) {
  const { t, locale } = useLocale()
  const part = percent(budget)
  return (
    <div className="grid w-full min-w-0 gap-1 text-sm">
      <span className="[overflow-wrap:anywhere]">{whose(t, budget, project)}</span>
      <span className="h-2 overflow-hidden rounded-full bg-[var(--nx-divider)]" aria-hidden>
        <span className="block h-full rounded-full" style={{ width: `${Math.min(100, part)}%`, background: part >= 100 ? 'var(--nx-err)' : part >= 80 ? 'var(--nx-warn)' : 'var(--nx-ok)' }} />
      </span>
      <span className="text-fg-dim tabular-nums">{t('models.part', { used: usedOf(t, locale, budget), n: part })}</span>
    </div>
  )
}

/** The models that are connected (#486). Everybody sees what they spend; only an administrator changes them. */
export function ModelsPage() {
  const { t, locale, apiError } = useLocale()
  const navigate = useNavigate()
  const { isAdmin } = useRole()
  const [data, setData] = useState<{ models: SandboxModel[]; projects: Project[] } | null>(null)
  const [error, setError] = useState('')
  const [connecting, setConnecting] = useState(false)

  const refresh = useCallback(async () => {
    try {
      const [models, projects] = await Promise.all([listModels(), listProjects()])
      setData({ models, projects })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, 15_000)

  const project = (id: string) => data?.projects.find((item) => item.id === id)?.name ?? t('usage.projectGone')
  const columns = [t('ui.name'), t('ui.state'), t('models.month'), t('models.nearest'), t('models.usedBy')]
  return (
    <SandboxTabs subtitle={t('models.subtitle')} action={isAdmin && data?.models.length ? <Button type="button" onClick={() => setConnecting(true)}><Plus data-icon="inline-start" aria-hidden />{t('models.connect')}</Button> : null}>
      {error ? <ErrorState what={t('sandboxes.tab.models')} message={error} onRetry={() => void refresh()} /> : null}
      {!data ? (error ? null : <LoadingRows rows={3} columns={5} />) : data.models.length ? (
        <LayerCard flush aria-label={t('sandboxes.tab.models')}>
          <table className="nx-table nx-table--stack">
            <thead><tr>{columns.map((column) => <th key={column} scope="col">{column}</th>)}</tr></thead>
            <tbody>
              {data.models.map((model) => {
                const state = modelState(model)
                const budget = nearest(model)
                return (
                  <tr key={model.id}>
                    <td className="nx-cell-primary">
                      <div className="min-w-0 [overflow-wrap:anywhere]">
                        <Link to={`/sandboxes/models/${model.id}`} className="flex min-h-6 items-center hover:underline">{model.name}</Link>
                        <span className="block text-xs font-normal text-fg-dim">{t(`models.of.${model.provider}` as 'models.of.openai')}</span>
                      </div>
                    </td>
                    <td data-label={columns[1]}><StatusBadge tone={state.tone} label={t(state.label)} /></td>
                    <td data-label={columns[2]} className="tabular-nums">
                      <div>
                        {t('models.tokens', { n: short(locale, allTokens(model.month)) })}
                        {model.prices.length ? <span className="block text-fg-dim">{dollars(locale, model.month?.usd ?? 0)}</span> : null}
                      </div>
                    </td>
                    <td data-label={columns[3]}>{budget ? <BudgetBar budget={budget} project={project} /> : <span className="text-fg-dim">{t('models.free')}</span>}</td>
                    <td data-label={columns[4]}>{model.sandboxes === 1 ? t('models.sandboxes1') : t('models.sandboxes', { n: model.sandboxes })}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </LayerCard>
      ) : <ResourceEmpty framed icon={<BrainCircuit />} title={t('models.none')} description={t(isAdmin ? 'models.noneHint' : 'models.noneAsk')} actionLabel={isAdmin ? t('models.connect') : undefined} onAction={() => setConnecting(true)} />}
      {data?.models.length ? <p className="max-w-[70ch] text-sm text-fg-dim">{t('models.token')}</p> : null}
      <Dialog open={connecting} onOpenChange={setConnecting}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
          {connecting ? <ConnectForm onClose={() => setConnecting(false)} onDone={(model) => navigate(`/sandboxes/models/${model.id}`)} /> : null}
        </DialogContent>
      </Dialog>
    </SandboxTabs>
  )
}
