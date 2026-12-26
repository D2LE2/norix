import type { ReactNode } from 'react'
import { cn } from 'cn'

/** 30px title + 15px summary, actions on the right; stacks on narrow screens (NORIX_UI.md §4). */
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
        <h1 className="text-[25px] leading-[1.15] font-[650] tracking-[-0.012em] text-balance sm:text-[30px] text-fg">{title}</h1>
        {description ? <p className="mt-1 max-w-[70ch] text-sm text-fg-dim">{description}</p> : null}
        {meta ? <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">{meta}</div> : null}
      </div>
      {actions ? <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div> : null}
    </header>
  )
}
