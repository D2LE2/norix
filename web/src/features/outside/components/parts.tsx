import '../../../shared/i18n/outside'
import { ArrowLeft } from 'lucide-react'
import { Link } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useLocale } from '../../../shared/i18n'
import { SecretText } from '../../../shared/ui/SecretText'

/** One of a few options, all of them in view. */
export function Options({ name, title, options, value, onChange, disabled }: { name: string; title: string; options: { value: string; label: string }[]; value: string; onChange: (value: string) => void; disabled?: boolean }) {
  return (
    <fieldset className="flex flex-col gap-2" disabled={disabled}>
      <legend className="mb-2 text-sm font-medium text-fg-dim">{title}</legend>
      <div className="flex flex-wrap gap-2">
        {options.map((option) => (
          <label key={option.value} className="flex min-h-10 cursor-pointer items-center gap-2 rounded-lg border border-[var(--nx-control-border)] px-3 text-sm has-checked:border-brand-text has-checked:bg-[var(--nx-brand-wash)] has-focus-visible:outline-2 has-focus-visible:outline-brand-text">
            <input type="radio" className="size-4 shrink-0 accent-[var(--nx-brand)]" name={name} value={option.value} checked={value === option.value} onChange={() => onChange(option.value)} />
            {option.label}
          </label>
        ))}
      </div>
    </fieldset>
  )
}

/** The key that Norix shows only once. */
export function SigningKey({ value, onClose }: { value: string; onClose: () => void }) {
  const { t } = useLocale()
  return (
    <div className="flex min-w-0 flex-col gap-6">
      <DialogHeader>
        <DialogTitle>{t('outside.key.title')}</DialogTitle>
        <DialogDescription>{t('outside.key.hint')}</DialogDescription>
      </DialogHeader>
      <SecretText value={value} testId="signing-key">
        <Button type="button" variant="outline" onClick={onClose}>{t('outside.key.done')}</Button>
      </SecretText>
    </div>
  )
}

export function Back({ to, label }: { to: string; label: string }) {
  return (
    <Link to={to} className="flex min-h-6 items-center gap-2 self-start text-sm font-medium text-brand-text hover:underline">
      <ArrowLeft className="size-4" aria-hidden />
      {label}
    </Link>
  )
}
