import type { ReactNode } from 'react'
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { Button } from '@/components/ui/button'
import { cn } from 'cn'

type Props = {
  icon: ReactNode
  title: string
  description: string
  actionLabel: string
  onAction?: () => void
  actionHref?: string
  className?: string
  /** Secondary outline action (optional). */
  secondaryLabel?: string
  onSecondary?: () => void
}

/** Dense Coolify-inspired empty state with one primary next-step CTA (#285). */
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
}: Props) {
  return (
    <Empty className={cn('border border-dashed py-8', className)}>
      <EmptyHeader>
        <EmptyMedia variant="icon">{icon}</EmptyMedia>
        <EmptyTitle>{title}</EmptyTitle>
        <EmptyDescription>{description}</EmptyDescription>
      </EmptyHeader>
      <EmptyContent className="flex flex-wrap items-center justify-center gap-2">
        {actionHref ? (
          <Button asChild size="sm">
            <a href={actionHref}>{actionLabel}</a>
          </Button>
        ) : (
          <Button type="button" size="sm" onClick={onAction}>
            {actionLabel}
          </Button>
        )}
        {secondaryLabel && onSecondary ? (
          <Button type="button" size="sm" variant="outline" onClick={onSecondary}>
            {secondaryLabel}
          </Button>
        ) : null}
      </EmptyContent>
    </Empty>
  )
}
