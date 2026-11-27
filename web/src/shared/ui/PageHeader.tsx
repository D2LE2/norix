import type { ReactNode } from 'react'
import { cn } from 'cn'

/** 24px title + 13px summary, actions on the right; stacks on narrow screens (NORIX_UI.md §4). */
export function PageHeader({
  title,
  description,
  actions,
  meta,
  className,
}: {
  title: ReactNode
  description?: ReactNode
  actions?: ReactNode
  /** Small line under the description (status, counts). */
  meta?: ReactNode
  className?: string
}) {
  return (
    <header className={cn('mb-6 flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between', className)}>
      <div className="min-w-0">
        <h1 className="text-2xl leading-8 font-semibold tracking-tight text-fg">{title}</h1>
        {description ? <p className="mt-1 max-w-[70ch] text-[13px] leading-5 text-fg-faint">{description}</p> : null}
        {meta ? <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[13px]">{meta}</div> : null}
      </div>
      {actions ? <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div> : null}
    </header>
  )
}
