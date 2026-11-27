import { useId, type ReactNode } from 'react'
import { Info } from 'lucide-react'
import { cn } from 'cn'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'

/**
 * Settings section (Coolify layer card): underlined anchor title, actions on the
 * right, a well with the form. Used identically by create wizards and edit pages
 * so configuring and editing a resource look the same.
 */
export function SettingsSection({
  id,
  title,
  description,
  actions,
  children,
  className,
}: {
  /** Anchor id; the title links to `#id` so the sidebar children can jump here. */
  id: string
  title: string
  description?: ReactNode
  actions?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section id={id} aria-labelledby={`${id}-title`} className={cn('nx-card scroll-mt-20', className)}>
      <div className="nx-card-head">
        <div className="min-w-0">
          <h2 id={`${id}-title`} className="nx-card-title">
            <a href={`#${id}`} className="underline decoration-[var(--nx-fg-faint)] underline-offset-4 hover:decoration-[var(--nx-fg)]">
              {title}
            </a>
          </h2>
          {description ? <p className="nx-card-desc">{description}</p> : null}
        </div>
        {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
      </div>
      <div className="nx-well flex flex-col gap-6">{children}</div>
    </section>
  )
}

/** Bold sub-heading inside a section well, separated from the previous group by a divider. */
export function FieldGroup({
  title,
  hint,
  children,
  className,
}: {
  title?: string
  hint?: string
  children: ReactNode
  className?: string
}) {
  return (
    <div className={cn('flex flex-col gap-4 [&+&]:border-t [&+&]:border-[var(--nx-divider)] [&+&]:pt-6', className)}>
      {title ? (
        <h3 className="flex items-center gap-1.5 text-sm font-semibold text-fg">
          {title}
          {hint ? <InfoHint text={hint} /> : null}
        </h3>
      ) : null}
      {children}
    </div>
  )
}

/** Two-column field grid (one column under 768px). */
export function FieldGrid({ children, columns = 2, className }: { children: ReactNode; columns?: 1 | 2 | 3; className?: string }) {
  return (
    <div
      className={cn(
        'grid gap-x-4 gap-y-4',
        columns === 2 && 'md:grid-cols-2',
        columns === 3 && 'md:grid-cols-3',
        className,
      )}
    >
      {children}
    </div>
  )
}

export function InfoHint({ text }: { text: string }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button type="button" className="inline-flex size-4 items-center justify-center rounded-full text-fg-faint hover:text-fg" aria-label={text}>
          <Info className="size-3.5" aria-hidden />
        </button>
      </TooltipTrigger>
      <TooltipContent className="max-w-72">{text}</TooltipContent>
    </Tooltip>
  )
}

/**
 * Label + optional ⓘ hint + control + help/error text. The render prop receives the
 * generated id and aria-describedby so the control is always labelled.
 */
export function FormField({
  label,
  hint,
  help,
  error,
  required,
  className,
  span,
  children,
}: {
  label: string
  hint?: string
  help?: ReactNode
  error?: string | null
  required?: boolean
  className?: string
  /** Span both columns of a FieldGrid. */
  span?: boolean
  children: (props: { id: string; 'aria-describedby'?: string; 'aria-invalid'?: boolean }) => ReactNode
}) {
  const id = useId()
  const helpId = help || error ? `${id}-help` : undefined
  return (
    <div className={cn('flex min-w-0 flex-col gap-1.5', span && 'md:col-span-full', className)}>
      <div className="flex items-center gap-1.5">
        <label htmlFor={id} className="text-[13px] font-medium text-fg-dim">
          {label}
          {required ? (
            <span className="ml-0.5 text-err" aria-hidden>
              *
            </span>
          ) : null}
        </label>
        {hint ? <InfoHint text={hint} /> : null}
      </div>
      {children({ id, 'aria-describedby': helpId, 'aria-invalid': error ? true : undefined })}
      {error ? (
        <p id={helpId} className="text-[12px] text-err" role="alert">
          {error}
        </p>
      ) : help ? (
        <p id={helpId} className="text-[12px] text-fg-faint">
          {help}
        </p>
      ) : null}
    </div>
  )
}

/** Toggle row: label + hint on the left, control (checkbox/switch) on the right. */
export function ToggleRow({
  label,
  hint,
  checked,
  onChange,
  disabled,
}: {
  label: string
  hint?: string
  checked: boolean
  onChange: (next: boolean) => void
  disabled?: boolean
}) {
  const id = useId()
  return (
    <div className="flex min-h-9 items-center justify-between gap-4 rounded-md px-2.5 hover:bg-hover">
      <span className="flex items-center gap-1.5">
        <label htmlFor={id} className="text-[13px] text-fg-dim">
          {label}
        </label>
        {hint ? <InfoHint text={hint} /> : null}
      </span>
      <input
        id={id}
        type="checkbox"
        role="switch"
        aria-checked={checked}
        checked={checked}
        disabled={disabled}
        onChange={(event) => onChange(event.target.checked)}
        className="size-4 accent-[var(--nx-brand)]"
      />
    </div>
  )
}

/**
 * Danger zone (Coolify): red-tinted box, "Permanent" marker, the resource name in
 * bold, consequence bullets and the destructive trigger on the right.
 */
export function DangerZone({
  title,
  permanentLabel,
  description,
  consequences,
  action,
}: {
  title: string
  permanentLabel: string
  description: ReactNode
  consequences?: string[]
  action: ReactNode
}) {
  return (
    <div className="flex flex-col gap-4 rounded-lg border border-[color-mix(in_srgb,var(--nx-err)_35%,transparent)] bg-[color-mix(in_srgb,var(--nx-err)_6%,transparent)] p-5 sm:flex-row sm:items-start sm:justify-between">
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-sm font-semibold text-fg">{title}</h3>
          <span className="nx-status h-6 rounded-full bg-hover px-2.5 text-[12px]" data-tone="err">
            <span className="nx-status-dot" aria-hidden />
            {permanentLabel}
          </span>
        </div>
        <p className="mt-2 max-w-[70ch] text-[13px] leading-5 text-fg-dim">{description}</p>
        {consequences?.length ? (
          <ul className="mt-2 list-disc space-y-1 pl-5 text-[12.5px] text-fg-faint">
            {consequences.map((line) => (
              <li key={line}>{line}</li>
            ))}
          </ul>
        ) : null}
      </div>
      <div className="shrink-0">{action}</div>
    </div>
  )
}

/** Stat tile for family overviews (icon tile, big count, title, description). */
export function StatTile({
  icon,
  value,
  title,
  description,
  href,
}: {
  icon: ReactNode
  value: ReactNode
  title: string
  description?: string
  href?: string
}) {
  const body = (
    <>
      <div className="flex items-start justify-between">
        <span className="nx-tile" aria-hidden>
          {icon}
        </span>
        <span className="text-2xl font-semibold tabular-nums text-fg">{value}</span>
      </div>
      <div className="mt-4">
        <p className="text-[13px] font-semibold text-fg">{title}</p>
        {description ? <p className="mt-0.5 text-[12px] text-fg-faint">{description}</p> : null}
      </div>
    </>
  )
  const cls = 'block rounded-xl border border-[var(--nx-card-border)] bg-well p-3.5 transition-colors'
  return href ? (
    <a href={href} className={cn(cls, 'hover:border-[var(--nx-control-border)]')}>
      {body}
    </a>
  ) : (
    <div className={cls}>{body}</div>
  )
}
