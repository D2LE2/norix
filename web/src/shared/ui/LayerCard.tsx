import type { ReactNode } from 'react'
import { cn } from 'cn'

/**
 * Card anatomy: outer box (12px) → title row → well (8px). Use `flush` for tables
 * and lists that touch the edge. One collection per card (NORIX_UI.md §4).
 */
export function LayerCard({
  title,
  description,
  actions,
  children,
  flush = false,
  className,
  wellClassName,
  id,
  as: As = 'section',
  'aria-label': ariaLabel,
}: {
  title?: ReactNode
  description?: ReactNode
  actions?: ReactNode
  children: ReactNode
  flush?: boolean
  className?: string
  wellClassName?: string
  id?: string
  as?: 'section' | 'div'
  'aria-label'?: string
}) {
  const headingId = id ? `${id}-title` : undefined
  return (
    <As
      id={id}
      className={cn('nx-card', className)}
      aria-labelledby={title && headingId ? headingId : undefined}
      aria-label={!title ? ariaLabel : undefined}
    >
      {title || actions ? (
        <div className="nx-card-head">
          <div className="min-w-0">
            {title ? (
              <h2 id={headingId} className="nx-card-title">
                {title}
              </h2>
            ) : null}
            {description ? <p className="nx-card-desc">{description}</p> : null}
          </div>
          {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
        </div>
      ) : null}
      <div className={cn('nx-well', flush && 'nx-well--flush', wellClassName)}>{children}</div>
    </As>
  )
}

/** Toolbar row at the top of a flush well (search left, filters/actions right). */
export function CardToolbar({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div
      className={cn(
        'flex flex-wrap items-center gap-2 border-b border-[var(--nx-divider)] px-3 py-2.5 sm:px-4',
        className,
      )}
    >
      {children}
    </div>
  )
}
