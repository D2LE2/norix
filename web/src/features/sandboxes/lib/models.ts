import type { SandboxModel, SandboxModelBudget, SandboxModelTokens } from '../../../gen/v1/sandbox_pb'
import type { MessageKey, TFn } from '../../../shared/i18n'
import type { StatusTone } from '../../../shared/ui/StatusBadge'

const STATES: Record<string, { tone: StatusTone; label: MessageKey }> = {
  checking: { tone: 'busy', label: 'models.state.checking' },
  works: { tone: 'ok', label: 'models.state.works' },
  low: { tone: 'warn', label: 'models.state.low' },
  used_up: { tone: 'err', label: 'models.state.used_up' },
  key_refused: { tone: 'err', label: 'models.state.key_refused' },
}
export const modelState = (model: SandboxModel) => STATES[model.state] ?? STATES.checking

/** 1,234 or 1.2M. */
export const short = (locale: string, n: bigint | number) => Number(n).toLocaleString(locale, Number(n) < 10_000 ? {} : { notation: 'compact', maximumFractionDigits: 1 })
export const dollars = (locale: string, n: number) => n.toLocaleString(locale, { style: 'currency', currency: 'USD', maximumFractionDigits: n > 0 && n < 1 ? 4 : 2 })
const amount = (locale: string, budget: SandboxModelBudget, n: number) => (budget.unit === 'usd' ? dollars(locale, n) : short(locale, n))

/** Everything that was used, without what nobody knows. */
export const allTokens = (tokens?: SandboxModelTokens) => (tokens ? tokens.input + tokens.cached + tokens.output : 0n)
export const percent = (budget: SandboxModelBudget) => Math.floor((budget.used / budget.limit) * 100)
export const nearest = (model: SandboxModel) => model.budgets.find((item) => item.id === model.nearestBudgetId)

/** "1.2M of 2M tokens". */
export const usedOf = (t: TFn, locale: string, budget: SandboxModelBudget) => t(budget.unit === 'usd' ? 'models.usedOf' : 'models.usedOfTokens', { used: amount(locale, budget, budget.used), limit: amount(locale, budget, budget.limit) })

/** "All the team, each day". */
export function whose(t: TFn, budget: SandboxModelBudget, project: (id: string) => string) {
  const who = budget.scope === 'project' ? t('models.for.named', { name: project(budget.projectId) }) : t(`models.for.${budget.scope}` as MessageKey)
  return t(`models.each.${budget.period}` as MessageKey, { who })
}

/** The one that is used up and comes back last: until then, nothing passes. */
export const blocker = (model: SandboxModel) => model.budgets.filter((item) => item.scope === 'organization' && item.used >= item.limit).sort((a, b) => Number(b.resetsAt - a.resetsAt))[0]

/** The last days, also the ones without anything. */
export function lastDays(now: number, days = 14) {
  return Array.from({ length: days }, (_, index) => new Date(now - (days - 1 - index) * 86_400_000).toISOString().slice(0, 10))
}

/** A number that a person wrote: "2000000", "2.000.000" or "2,000,000". */
export function wholeNumber(text: string): number | null {
  const clean = text.replace(/[\s.,_]/g, '')
  return /^\d+$/.test(clean) && Number(clean) > 0 ? Number(clean) : null
}

/** "0.3" or "0,3". */
export function decimal(text: string): number | null {
  const clean = text.trim().replace(',', '.')
  return /^\d+(\.\d+)?$/.test(clean) ? Number(clean) : null
}
