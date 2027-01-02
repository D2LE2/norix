import '../../../shared/i18n/sandboxes'
import { useCallback, useState, type FormEvent } from 'react'
import { BrainCircuit, Plus } from 'lucide-react'
import { useLocation, useNavigate, useParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { SandboxModel, SandboxModelBudget, SandboxModelPrice, SandboxModelUsage } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import '../../../shared/i18n/usage'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { paginate, Pagination } from '../../../shared/ui/Pagination'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { UsageChart } from '../../../shared/ui/UsageChart'
import { Back, Options } from '../../outside/components/parts'
import { listProjects } from '../../projects/services/projects-api'
import { allTokens, blocker, decimal, dollars, lastDays, modelState, percent, short, usedOf, whose, wholeNumber } from '../lib/models'
import { changeModelKey, disconnectModel, listModels, listModelUsage, setBudget, setPrices } from '../services/sandboxes-api'
import { BudgetBar } from './ModelsPage'
import { FormEnd, useSend } from './SandboxCopies'
import { useRole } from './SandboxTabs'

const LIST = '/sandboxes/models'
const DAY = 86_400
type By = 'sandbox' | 'project' | 'model'
type Data = { model?: SandboxModel; projects: Project[]; days: SandboxModelUsage[]; at: number }
type Open = 'key' | 'disconnect' | 'new-budget' | { budget: SandboxModelBudget } | { price?: SandboxModelPrice } | null

/** One model: its budgets, what it spent and who (#486). */
export function ModelPage() {
  const { modelId = '' } = useParams()
  const { t, locale, apiError } = useLocale()
  const navigate = useNavigate()
  const { isAdmin } = useRole()
  const [data, setData] = useState<Data | null>(null)
  const [error, setError] = useState('')
  const [dialog, setDialog] = useState<Open>(null)
  // The page of a sandbox comes here to give it more.
  const [raise, setRaise] = useState<string>((useLocation().state as { raise?: string } | null)?.raise ?? '')
  const [deleting, setDeleting] = useState<SandboxModelBudget | null>(null)

  const refresh = useCallback(async () => {
    try {
      const [models, projects] = await Promise.all([listModels(), listProjects()])
      const model = models.find((item) => item.id === modelId)
      setData({ model, projects, days: model ? await listModelUsage(modelId, 'day') : [], at: Date.now() })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [modelId, apiError])
  useRefresh(refresh, 15_000)

  const failure = error ? <ErrorState what={t('sandboxes.tab.models')} message={error} onRetry={() => void refresh()} /> : null
  const model = data?.model
  if (!model) {
    return (
      <section className="flex flex-col gap-6">
        <Back to={LIST} label={t('sandboxes.tab.models')} />
        <h1 className="sr-only">{t('sandboxes.tab.models')}</h1>
        {failure}
        {data ? <ResourceEmpty framed icon={<BrainCircuit />} title={t('models.missing')} description={t('models.missingHint')} actionLabel={t('models.see')} actionHref={LIST} /> : error ? null : <LoadingRows rows={3} columns={3} />}
      </section>
    )
  }

  const state = modelState(model)
  const project = (id: string) => data.projects.find((item) => item.id === id)?.name ?? t('usage.projectGone')
  const stops = blocker(model)
  const near = model.budgets.find((item) => item.id === model.nearestBudgetId)
  const tight = stops ?? (near && percent(near) >= 80 ? near : undefined)
  const asked = raise && !dialog ? model.budgets.find((item) => item.id === raise) : undefined
  const open: Open = asked ? { budget: asked } : dialog
  const close = () => { setDialog(null); setRaise('') }
  const done = () => { close(); void refresh() }
  const about = [t(`models.of.${model.provider}` as MessageKey), model.provider === 'compatible' ? model.address : '', model.requestsPerMinute ? t('models.limitMinute', { n: model.requestsPerMinute }) : ''].filter(Boolean).join(' · ')
  return (
    <section className="flex flex-col gap-6">
      <Back to={LIST} label={t('sandboxes.tab.models')} />
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h1 className="nx-title [overflow-wrap:anywhere]">{model.name}</h1>
          <div className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-fg-dim">
            <StatusBadge live tone={state.tone} label={t(state.label)} />
            <span className="[overflow-wrap:anywhere]">{about}</span>
          </div>
        </div>
        {isAdmin ? (
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="outline" onClick={() => setDialog('key')}>{t('models.changeKey')}</Button>
            <Button type="button" variant="destructive" onClick={() => setDialog('disconnect')}>{t('models.disconnect')}</Button>
          </div>
        ) : null}
      </header>
      {failure}
      {model.state === 'key_refused' ? (
        <section role="alert" className="rounded-2xl bg-err-wash px-(--nx-pad) py-4 text-sm">
          <h2 className="mb-1 text-base font-[650]">{t('models.refusedTitle')}</h2>
          <p className="max-w-[70ch] text-fg-dim">{t('models.refusedHint')}</p>
        </section>
      ) : tight ? (
        <section role={stops ? 'alert' : 'status'} className={`flex flex-col items-start gap-4 rounded-2xl px-(--nx-pad) py-4 text-sm ${stops ? 'bg-err-wash' : 'border border-[var(--nx-card-border)] bg-well'}`}>
          <div>
            <h2 className={`mb-1 text-base font-[650] ${stops ? '' : 'text-warn-text'}`}>{t(stops ? 'models.emptyTitle' : 'models.lowTitle')}</h2>
            <p className="max-w-[70ch] text-fg-dim">{whose(t, tight, project)}: {usedOf(t, locale, tight)}. {t(stops ? 'models.emptyHint' : 'models.lowHint', { when: whenText(locale, tight.resetsAt) })}</p>
          </div>
          {isAdmin ? <Button type="button" onClick={() => setDialog({ budget: tight })}>{t('models.raise')}</Button> : null}
        </section>
      ) : model.state === 'checking' ? <p className="max-w-[70ch] text-sm text-fg-dim">{t('models.checkingHint')}</p> : null}

      <LayerCard flush={model.budgets.length > 0} title={t('models.budgets')} description={t('models.budgetsHint')} actions={isAdmin ? <Button type="button" variant="outline" onClick={() => setDialog('new-budget')}><Plus data-icon="inline-start" aria-hidden />{t('models.newBudget')}</Button> : null}>
        {model.budgets.length ? (
          <ul className="divide-y divide-[var(--nx-divider)]">
            {model.budgets.map((budget) => (
              <li key={budget.id} className="flex flex-wrap items-center justify-between gap-4 px-(--nx-pad) py-4">
                <div className="min-w-0 flex-1 basis-60"><BudgetBar budget={budget} project={project} /></div>
                {isAdmin ? (
                  <div className="flex gap-2">
                    <Button type="button" size="sm" variant="outline" aria-label={t('models.changeNamed', { name: whose(t, budget, project) })} onClick={() => setDialog({ budget })}>{t('models.change')}</Button>
                    <Button type="button" size="sm" variant="ghost" className="text-err" aria-label={t('saved.deleteNamed', { name: whose(t, budget, project) })} onClick={() => setDeleting(budget)}>{t('common.delete')}</Button>
                  </div>
                ) : null}
              </li>
            ))}
          </ul>
        ) : <p className="max-w-[70ch] text-sm text-fg-dim">{t('models.budgetsNone')}</p>}
      </LayerCard>

      <Spent model={model} days={data.days} now={data.at} />
      <WhoSpends key={model.id} model={model} project={project} />

      <LayerCard flush={model.prices.length > 0} title={t('models.prices')} description={t('models.pricesHint')} actions={isAdmin ? <Button type="button" variant="outline" onClick={() => setDialog({ price: undefined })}><Plus data-icon="inline-start" aria-hidden />{t('models.newPrice')}</Button> : null}>
        {model.prices.length ? (
          <table className="nx-table nx-table--stack">
            <thead><tr>{[t('models.model'), t('models.sent'), t('models.cached'), t('models.received')].map((column) => <th key={column} scope="col">{column}</th>)}{isAdmin ? <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th> : null}</tr></thead>
            <tbody>
              {model.prices.map((price) => (
                <tr key={price.model}>
                  <td className="nx-cell-primary"><span className="[overflow-wrap:anywhere]">{price.model}</span></td>
                  <td data-label={t('models.sent')} className="tabular-nums">{dollars(locale, price.input)}</td>
                  <td data-label={t('models.cached')} className="tabular-nums">{dollars(locale, price.cached)}</td>
                  <td data-label={t('models.received')} className="tabular-nums">{dollars(locale, price.output)}</td>
                  {isAdmin ? <td className="nx-cell-actions"><Button type="button" size="sm" variant="outline" aria-label={t('models.changeNamed', { name: price.model })} onClick={() => setDialog({ price })}>{t('models.change')}</Button></td> : null}
                </tr>
              ))}
            </tbody>
          </table>
        ) : <p className="max-w-[70ch] text-sm text-fg-dim">{t('models.pricesNone')}</p>}
      </LayerCard>

      <Dialog open={!!open && open !== 'disconnect'} onOpenChange={close}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto">
          {open === 'key' ? <KeyForm model={model} onClose={close} onDone={done} />
            : open === 'new-budget' ? <BudgetForm model={model} projects={data.projects} onClose={close} onDone={done} />
              : open && typeof open === 'object' ? 'budget' in open ? <BudgetForm model={model} projects={data.projects} from={open.budget} onClose={close} onDone={done} />
                : <PriceForm model={model} from={open.price} onClose={close} onDone={done} /> : null}
        </DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={dialog === 'disconnect'}
        onOpenChange={() => setDialog(null)}
        title={t('models.disconnectTitle', { name: model.name })}
        description={`${t('models.disconnectBody')} ${model.sandboxes ? t(model.sandboxes === 1 ? 'models.disconnectUsed1' : 'models.disconnectUsed', { n: model.sandboxes }) : ''}`.trim()}
        actionLabel={t('models.disconnect')}
        onConfirm={() => disconnectModel(model.id)}
        success={t('models.disconnected', { name: model.name })}
        onDone={() => navigate(LIST)}
      />
      <ConfirmDestructiveDialog
        open={!!deleting}
        onOpenChange={() => setDeleting(null)}
        title={t('models.budgetDelete')}
        description={deleting ? t('models.budgetDeleteBody', { name: whose(t, deleting, project) }) : ''}
        actionLabel={t('common.delete')}
        onConfirm={() => (deleting ? setBudget(model.id, { id: deleting.id, limit: 0 }) : Promise.resolve())}
        success={t('models.budgetDeleted')}
        onDone={refresh}
      />
    </section>
  )
}

const whenText = (locale: string, seconds: bigint) => new Date(Number(seconds) * 1000).toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'short' })

function Spent({ model, days, now }: { model: SandboxModel; days: SandboxModelUsage[]; now: number }) {
  const { t, locale } = useLocale()
  const wanted = lastDays(now)
  const points = wanted.map((day) => {
    const tokens = days.find((item) => item.day === day)?.tokens
    return { day, at: Date.parse(`${day}T00:00:00Z`) / 1000, tokens, value: Number(allTokens(tokens)) }
  })
  const dayText = (seconds: number) => new Date(seconds * 1000).toLocaleDateString(locale, { timeZone: 'UTC', day: 'numeric', month: 'short' })
  const max = Math.max(...points.map((point) => point.value))
  const top = points.find((point) => point.value === max)
  const unknown = points.reduce((all, point) => all + Number(point.tokens?.unknownRequests ?? 0n), 0)
  const priced = model.prices.length > 0
  const today = points[points.length - 1]
  return (
    <LayerCard title={t('models.spent')} description={t('models.spentHint')}>
      {max > 0 || unknown ? (
        <div className="flex flex-col gap-4">
          <UsageChart
            label={t('models.perDay')} period={t('models.period')} value={t('models.todayN', { n: short(locale, today.value) })}
            points={points} peak={top && max > 0 ? top : null} max={max} cap={short(locale, max)} from={points[0].at} to={today.at} gap={DAY * 1.5}
            format={(value) => t('models.tokens', { n: short(locale, value) })} time={dayText} color="var(--chart-1)"
          />
          {unknown ? <p className="max-w-[70ch] text-sm text-warn-text">{t(unknown === 1 ? 'models.unknown1' : 'models.unknown', { n: unknown })}</p> : null}
          <details>
            <summary className="cursor-pointer text-sm underline underline-offset-4">{t('usage.table')}</summary>
            <div className="mt-4 max-h-80 overflow-auto" tabIndex={0} role="region" aria-label={t('usage.table')}>
              <table className="w-full text-left text-sm tabular-nums">
                <thead className="text-fg-dim"><tr>{[t('usage.day'), t('models.sent'), t('models.cached'), t('models.received'), ...(priced ? [t('models.cost')] : [])].map((name) => <th key={name} scope="col" className="py-2 pr-4 font-medium">{name}</th>)}</tr></thead>
                <tbody className="divide-y divide-[var(--nx-divider)]">
                  {points.toReversed().map((point) => (
                    <tr key={point.day}>
                      <td className="py-2 pr-4">{dayText(point.at)}</td>
                      {[point.tokens?.input, point.tokens?.cached, point.tokens?.output].map((n, index) => <td key={index} className="py-2 pr-4">{Number(n ?? 0n).toLocaleString(locale)}</td>)}
                      {priced ? <td className="py-2 pr-4">{dollars(locale, point.tokens?.usd ?? 0)}</td> : null}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </details>
        </div>
      ) : <p className="text-sm text-fg-dim">{t('models.spentNone')}</p>}
    </LayerCard>
  )
}

function WhoSpends({ model, project }: { model: SandboxModel; project: (id: string) => string }) {
  const { t, locale, apiError } = useLocale()
  const [by, setBy] = useState<By>('sandbox')
  const [data, setData] = useState<{ by: By; usage: SandboxModelUsage[] } | null>(null)
  const [error, setError] = useState('')
  const [page, setPage] = useState(0)
  const [pageSize, setPageSize] = useState(25)
  const refresh = useCallback(() => listModelUsage(model.id, by).then((usage) => { setData({ by, usage }); setError('') }, (cause) => setError(apiError(cause))), [model.id, by, apiError])
  useRefresh(refresh, 15_000)
  const shown = data?.by === by ? data.usage : null
  const priced = model.prices.length > 0
  const name = (item: SandboxModelUsage) => (by === 'sandbox' ? item.sandboxName : by === 'project' ? project(item.projectId) : item.model === 'others' ? t('models.others') : item.model)
  const columns = [t(`models.by.${by}`), t('models.sent'), t('models.cached'), t('models.received'), ...(priced ? [t('models.cost')] : [])]
  return (
    <LayerCard title={t('models.who')} description={t('models.whoHint')}>
      <div className="flex flex-col gap-6">
        <Options name="who" title={t('usage.by')} value={by} onChange={(next) => { setBy(next as By); setPage(0) }} options={[{ value: 'sandbox', label: t('usage.bySandbox') }, { value: 'project', label: t('usage.byProject') }, { value: 'model', label: t('models.byModel') }]} />
        {error ? <ErrorState what={t('models.who')} message={error} onRetry={() => void refresh()} /> : null}
        {!shown ? (error ? null : <LoadingRows rows={3} columns={4} />) : shown.length ? (
          <div>
            <table className="nx-table nx-table--stack">
              <thead><tr>{columns.map((column) => <th key={column} scope="col">{column}</th>)}</tr></thead>
              <tbody>
                {paginate(shown, page, pageSize).map((item) => (
                  <tr key={item.sandboxId || item.projectId || item.model}>
                    <td className="nx-cell-primary">
                      <div className="min-w-0 [overflow-wrap:anywhere]">
                        {name(item)}
                        {by === 'sandbox' ? <span className="block text-xs font-normal text-fg-dim">{project(item.projectId)}</span> : null}
                        {item.tokens?.unknownRequests ? <span className="block text-xs font-normal text-warn-text">{t(item.tokens.unknownRequests === 1n ? 'models.unknownShort1' : 'models.unknownShort', { n: String(item.tokens.unknownRequests) })}</span> : null}
                      </div>
                    </td>
                    {[item.tokens?.input, item.tokens?.cached, item.tokens?.output].map((n, index) => <td key={index} data-label={columns[index + 1]} className="tabular-nums">{Number(n ?? 0n).toLocaleString(locale)}</td>)}
                    {priced ? <td data-label={t('models.cost')} className="tabular-nums">{dollars(locale, item.tokens?.usd ?? 0)}</td> : null}
                  </tr>
                ))}
              </tbody>
            </table>
            <Pagination page={page} pageSize={pageSize} total={shown.length} onPageChange={setPage} onPageSizeChange={(size) => { setPageSize(size); setPage(0) }} />
          </div>
        ) : <p className="text-sm text-fg-dim">{t('models.spentNone')}</p>}
      </div>
    </LayerCard>
  )
}

function KeyForm({ model, onClose, onDone }: { model: SandboxModel; onClose: () => void; onDone: () => void }) {
  const { t } = useLocale()
  const { busy, error, send } = useSend()
  const [key, setKey] = useState('')
  const [refused, setRefused] = useState(false)
  function submit(event: FormEvent) {
    event.preventDefault()
    setRefused(false)
    void send(async () => {
      const now = await changeModelKey(model.id, key.trim())
      if (now?.state === 'key_refused') {
        setRefused(true)
        throw new Error('the provider refused the key')
      }
      toast.success(t('models.keyChanged'))
      onDone()
    })
  }
  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{t('models.changeKey')}</DialogTitle>
        <DialogDescription>{t('models.changeKeyHint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('sandboxes.modelKey')} help={t('models.keyHelp')}>
        {(field) => <PasswordInput {...field} required autoComplete="off" disabled={busy} value={key} onChange={(event) => setKey(event.target.value)} />}
      </FormField>
      <FormEnd busy={busy} error={refused ? t('models.refusedAgain') : error} wait={t('models.busy')} action={t('models.saveKey')} onClose={onClose} disabled={!key.trim()} />
    </form>
  )
}

function BudgetForm({ model, projects, from, onClose, onDone }: { model: SandboxModel; projects: Project[]; from?: SandboxModelBudget; onClose: () => void; onDone: () => void }) {
  const { t } = useLocale()
  const { busy, error, send } = useSend()
  const [scope, setScope] = useState(from?.scope ?? 'sandbox')
  const [projectId, setProjectId] = useState(from?.projectId || projects[0]?.id || '')
  const [unit, setUnit] = useState(from?.unit ?? 'tokens')
  const [period, setPeriod] = useState(from?.period ?? 'day')
  const [limit, setLimit] = useState(from ? String(from.limit) : '')
  const amount = unit === 'usd' ? decimal(limit) : wholeNumber(limit)
  const needsPrices = unit === 'usd' && !model.prices.length
  function submit(event: FormEvent) {
    event.preventDefault()
    void send(async () => {
      await setBudget(model.id, { id: from?.id, scope, projectId: scope === 'project' ? projectId : '', unit, period, limit: amount ?? 0 })
      toast.success(t('models.budgetSaved'))
      onDone()
    })
  }
  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{t(from ? 'models.changeBudget' : 'models.newBudget')}</DialogTitle>
        <DialogDescription>{t('models.budgetHint')}</DialogDescription>
      </DialogHeader>
      <Options name="scope" title={t('models.for')} value={scope} onChange={setScope} disabled={busy} options={[{ value: 'organization', label: t('models.for.organization') }, { value: 'project', label: t('models.for.project') }, { value: 'sandbox', label: t('models.for.sandbox') }]} />
      {scope === 'project' ? (
        <FormField label={t('usage.project')}>
          {(field) => <FormSelect id={field.id} className="w-full" value={projectId} onValueChange={setProjectId} disabled={busy} options={projects.map((item) => ({ value: item.id, label: item.name }))} />}
        </FormField>
      ) : null}
      <Options name="unit" title={t('models.unit')} value={unit} onChange={setUnit} disabled={busy} options={[{ value: 'tokens', label: t('models.unit.tokens') }, { value: 'usd', label: t('models.unit.usd') }]} />
      {needsPrices ? <p className="text-sm text-warn-text">{t('models.needsPrices')}</p> : null}
      <Options name="period" title={t('models.every')} value={period} onChange={setPeriod} disabled={busy} options={['day', 'week', 'month'].map((value) => ({ value, label: t(`models.period.${value}` as MessageKey) }))} />
      <FormField label={t('models.limit')} help={unit === 'tokens' ? t('models.token') : undefined} error={limit && !amount ? t('models.numberWrong') : undefined}>
        {(field) => <Input {...field} required inputMode="decimal" autoComplete="off" disabled={busy} value={limit} onChange={(event) => setLimit(event.target.value)} />}
      </FormField>
      <FormEnd busy={busy} error={error} wait={t('models.saving')} action={t('models.saveBudget')} onClose={onClose} disabled={!amount || needsPrices || (scope === 'project' && !projectId)} />
    </form>
  )
}

function PriceForm({ model, from, onClose, onDone }: { model: SandboxModel; from?: SandboxModelPrice; onClose: () => void; onDone: () => void }) {
  const { t } = useLocale()
  const { busy, error, send } = useSend()
  const [name, setName] = useState(from?.model ?? '')
  const [prices, setThem] = useState(from ? [from.input, from.cached, from.output].map(String) : ['', '', ''])
  const [input, cached, output] = prices.map(decimal)
  const good = input !== null && cached !== null && output !== null
  const others = model.prices.filter((item) => item.model !== from?.model && item.model !== name.trim())
  const save = (all: { model: string; input: number; cached: number; output: number }[]) => send(async () => {
    await setPrices(model.id, all)
    toast.success(t('models.pricesSaved'))
    onDone()
  })
  function submit(event: FormEvent) {
    event.preventDefault()
    if (good) void save([...others, { model: name.trim(), input, cached, output }])
  }
  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{t(from ? 'models.changePrice' : 'models.newPrice')}</DialogTitle>
        <DialogDescription>{t('models.priceHint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('models.model')} help={t('models.modelHelp')}>
        {(field) => <Input {...field} required autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" maxLength={120} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      <div className="grid gap-4 sm:grid-cols-3">
        {[t('models.sent'), t('models.cached'), t('models.received')].map((label, index) => (
          <FormField key={label} label={label} error={prices[index] && decimal(prices[index]) === null ? t('models.numberWrong') : undefined}>
            {(field) => <Input {...field} required inputMode="decimal" autoComplete="off" disabled={busy} value={prices[index]} onChange={(event) => setThem(prices.map((old, at) => (at === index ? event.target.value : old)))} />}
          </FormField>
        ))}
      </div>
      {from ? <Button type="button" variant="ghost" className="self-start text-err" disabled={busy} onClick={() => void save(others)}>{t('models.forgetPrice')}</Button> : null}
      <FormEnd busy={busy} error={error} wait={t('models.saving')} action={t('models.savePrice')} onClose={onClose} disabled={!name.trim() || !good} />
    </form>
  )
}
