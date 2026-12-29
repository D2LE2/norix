import { Check, Loader2 } from 'lucide-react'
import { cn } from 'cn'
import { useLocale, type MessageKey } from '../../../shared/i18n'

const STEPS: { id: string; text: MessageKey; git?: boolean }[] = [
  { id: 'pending', text: 'deploy.step.queued' },
  { id: 'building', text: 'deploy.step.building', git: true },
  { id: 'deploying', text: 'deploy.step.starting' },
  { id: 'running', text: 'deploy.step.running' },
]

/** How far the deployment is. An app from an image has nothing to build. */
export function DeployProgressSteps({ status, fromGit }: { status: string; fromGit: boolean }) {
  const { t } = useLocale()
  const steps = STEPS.filter((step) => fromGit || !step.git)
  const current = steps.findIndex((step) => step.id === status)
  return (
    <ol className="nx-card flex flex-col gap-4 px-(--nx-pad) py-4 sm:flex-row sm:gap-8" aria-label={t('deploy.progress')}>
      {steps.map((step, index) => (
        <li key={step.id} aria-current={index === current ? 'step' : undefined} className={cn('flex items-center gap-2 text-sm', index > current ? 'text-fg-faint' : 'font-medium text-fg')}>
          {index < current ? (
            <Check className="size-4 text-brand-text" aria-hidden />
          ) : index === current ? (
            <Loader2 className="size-4 animate-spin text-brand-text" aria-hidden />
          ) : (
            <span className="mx-1 size-2 rounded-full bg-current opacity-40" aria-hidden />
          )}
          {t(step.text)}
        </li>
      ))}
    </ol>
  )
}
