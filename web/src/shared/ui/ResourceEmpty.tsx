import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { cn } from 'cn'

type Props = {
  icon: ReactNode
  title: string
  description: string
  actionLabel?: string
  onAction?: () => void
  /** In-app route (uses the router) or absolute URL. */
  actionHref?: string
  className?: string
  secondaryLabel?: string
  onSecondary?: () => void
  secondaryHref?: string
  /** `framed` renders its own card; default sits inside an existing card well. */
  framed?: boolean
  size?: 'sm' | 'md' | 'lg'
}

/** Empty state: icon tile, title, one-line direction and one primary next step (#285, #311). */
export function ResourceEmpty({
  icon,
  title,
  description,
  actionLabel,
  onAction,
  actionHref,
  className,
  secondaryLabel,
  onSecondary,
  secondaryHref,
  framed = false,
  size = 'md',
}: Props) {
  const internal = (href: string) => href.startsWith('/') && !href.startsWith('//') && !href.startsWith('/api')
  const body = (
    <div
      className={cn(
        'flex flex-col items-center justify-center px-6 text-center',
        size === 'sm' && 'min-h-32 py-6',
        size === 'md' && 'min-h-44 py-10',
        size === 'lg' && 'min-h-80 py-14',
        className,
      )}
    >
      <div className="nx-tile mb-4 !size-11 [&_svg]:!size-5" aria-hidden>
        {icon}
      </div>
      <h3 className="text-sm font-medium text-fg">{title}</h3>
      <p className="mt-1 max-w-md text-[13px] leading-5 text-fg-faint">{description}</p>
      {actionLabel || secondaryLabel ? (
        <div className="mt-5 flex flex-wrap items-center justify-center gap-2">
          {actionLabel ? (
            actionHref ? (
              <Button asChild size="sm">
                {internal(actionHref) ? <Link to={actionHref}>{actionLabel}</Link> : <a href={actionHref}>{actionLabel}</a>}
              </Button>
            ) : (
              <Button type="button" size="sm" onClick={onAction}>
                {actionLabel}
              </Button>
            )
          ) : null}
          {secondaryLabel && (onSecondary || secondaryHref) ? (
            secondaryHref ? (
              <Button asChild size="sm" variant="outline">
                {internal(secondaryHref) ? <Link to={secondaryHref}>{secondaryLabel}</Link> : <a href={secondaryHref}>{secondaryLabel}</a>}
              </Button>
            ) : (
              <Button type="button" size="sm" variant="outline" onClick={onSecondary}>
                {secondaryLabel}
              </Button>
            )
          ) : null}
        </div>
      ) : null}
    </div>
  )
  if (!framed) return body
  return (
    <div className="nx-card">
      <div className="nx-well">{body}</div>
    </div>
  )
}
