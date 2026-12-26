import { Check, Circle, Loader2, X } from 'lucide-react'
import { cn } from 'cn'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { StatusBadge } from '../../../shared/ui/StatusBadge'

export type DeployStepId = 'queued' | 'building' | 'scheduled' | 'running' | 'routed'

export interface DeployStep {
  id: DeployStepId
  label: MessageKey
}

const STEPS: DeployStep[] = [
  { id: 'queued', label: 'deploy.step.queued' },
  { id: 'building', label: 'deploy.step.building' },
  { id: 'scheduled', label: 'deploy.step.scheduled' },
  { id: 'running', label: 'deploy.step.running' },
  { id: 'routed', label: 'deploy.step.routed' },
]

/** Index of the in-progress step, or `STEPS.length` when the pipeline is fully complete. */
function activeIndex(status: string, hasEndpoint: boolean, sourceKind: string): number {
  switch (status) {
    case 'pending':
      return 0
    case 'building':
      return 1
    case 'deploying':
      return 2
    case 'running':
      // With a published endpoint the route step is done — return past the last index
      // so every step renders as checkmarks (no infinite spinner on "Routed").
      return hasEndpoint ? STEPS.length : 3
    case 'failed':
      if (sourceKind === 'git') return 1
      return 2
    case 'stopped':
      return 0
    default:
      return 0
  }
}

interface DeployProgressStepsProps {
  status: string
  sourceKind?: string
  endpoint?: string
  lastError?: string
}

export function DeployProgressSteps({
  status,
  sourceKind = 'image',
  endpoint = '',
  lastError = '',
}: DeployProgressStepsProps) {
  const { t } = useLocale()
  const current = activeIndex(status, !!endpoint, sourceKind)
  const failed = status === 'failed'

  return (
    <div className="rounded-lg border bg-card px-3 py-2.5" aria-label={t('deploy.progress')}>
      <div className="mb-2 flex items-center justify-between gap-2">
        <strong className="text-xs font-medium text-muted-foreground">
          {t('deploy.progress')}
        </strong>
        <StatusBadge status={status || 'pending'} />
      </div>
      <ol className="flex flex-wrap items-center gap-1 sm:gap-0">
        {STEPS.map((step, index) => {
          let state: 'done' | 'current' | 'todo' | 'fail' = 'todo'
          if (failed && index === current) state = 'fail'
          else if (index < current) state = 'done'
          else if (index === current) state = 'current'

          return (
            <li key={step.id} className="flex items-center gap-1.5 sm:flex-1">
              <span
                className={cn(
                  'inline-flex size-6 shrink-0 items-center justify-center rounded-full border text-xs',
                  state === 'done' && 'border-primary bg-primary text-primary-foreground',
                  state === 'current' && 'border-primary text-brand-text',
                  state === 'fail' && 'border-destructive bg-destructive/10 text-destructive',
                  state === 'todo' && 'border-muted-foreground/30 text-muted-foreground',
                )}
                aria-hidden
              >
                {state === 'done' ? (
                  <Check className="size-3.5" />
                ) : state === 'fail' ? (
                  <X className="size-3.5" />
                ) : state === 'current' && !failed ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Circle className="size-2.5 fill-current opacity-40" />
                )}
              </span>
              <span
                className={cn(
                  'text-xs font-medium',
                  state === 'todo' && 'text-muted-foreground',
                  state === 'fail' && 'text-destructive',
                  (state === 'done' || state === 'current') && 'text-foreground',
                )}
              >
                {t(step.label)}
              </span>
              {index < STEPS.length - 1 ? (
                <span
                  className={cn(
                    'mx-1 hidden h-px flex-1 sm:block',
                    index < current ? 'bg-primary/50' : 'bg-border',
                  )}
                  aria-hidden
                />
              ) : null}
            </li>
          )
        })}
      </ol>
      {failed && lastError ? (
        <p className="mt-2 text-sm text-muted-foreground" role="status">
          {t('deploy.failedAt', { step: t(STEPS[Math.min(current, STEPS.length - 1)].label), error: lastError })}
        </p>
      ) : null}
    </div>
  )
}
