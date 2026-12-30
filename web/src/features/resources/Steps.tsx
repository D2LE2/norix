import { Check } from 'lucide-react'
import { useLocale } from '../../shared/i18n'

/** Choose, configure, deploy: where the person is while creating a resource (#331). */
export function Steps({ current }: { current: 0 | 1 }) {
  const { t } = useLocale()
  return (
    <ol className="mb-6 flex flex-wrap items-center gap-x-6 gap-y-2 text-sm" aria-label={t('create.steps')}>
      {[t('create.step.choose'), t('create.step.configure'), t('create.step.deploy')].map((name, index) => (
        <li key={name} aria-current={index === current ? 'step' : undefined} className={`flex items-center gap-2 ${index === current ? 'font-[650] text-fg' : 'text-fg-dim'}`}>
          <span className={`flex size-6 items-center justify-center rounded-full text-xs ${index <= current ? 'bg-[var(--nx-brand)] text-white' : 'border border-[var(--nx-control-border)]'}`}>
            {index < current ? <Check className="size-3.5" aria-label={t('common.done')} /> : index + 1}
          </span>
          {name}
        </li>
      ))}
    </ol>
  )
}
