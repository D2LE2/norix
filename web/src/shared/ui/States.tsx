import { AlertTriangle, RotateCw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { cn } from 'cn'
import { useLocale } from '../i18n'

/** Error state: says what failed, shows the server message, offers Retry (#311). */
export function ErrorState({
  what,
  message,
  onRetry,
  className,
}: {
  /** Localised noun phrase, e.g. "projects". */
  what: string
  message?: string
  onRetry?: () => void
  className?: string
}) {
  const { t } = useLocale()
  return (
    <div
      role="alert"
      className={cn(
        'flex flex-col gap-4 rounded-2xl bg-err-wash px-(--nx-pad) py-4 sm:flex-row sm:items-center sm:justify-between',
        className,
      )}
    >
      <div className="flex min-w-0 items-start gap-3">
        <AlertTriangle className="mt-1 size-4 shrink-0 text-err" aria-hidden />
        <div className="min-w-0">
          <p className="text-sm font-medium text-fg">{t('ui.loadFailed', { what })}</p>
          {message ? <p className="text-sm break-words text-fg-dim">{message}</p> : null}
        </div>
      </div>
      {onRetry ? (
        <Button type="button" variant="outline" size="sm" onClick={onRetry} className="self-start sm:self-auto">
          <RotateCw data-icon="inline-start" aria-hidden />
          {t('ui.retry')}
        </Button>
      ) : null}
    </div>
  )
}

/** Skeleton rows for a table or list while the first fetch runs. */
export function LoadingRows({ rows = 4, columns = 4, className }: { rows?: number; columns?: number; className?: string }) {
  const { t } = useLocale()
  return (
    <div className={cn('divide-y divide-[var(--nx-divider)]', className)} role="status" aria-label={t('ui.loading')}>
      {Array.from({ length: rows }).map((_, r) => (
        <div key={r} className="flex h-(--nx-row) items-center gap-6 px-(--nx-pad)">
          {Array.from({ length: columns }).map((__, c) => (
            <div
              key={c}
              className="nx-skeleton-row animate-pulse"
              style={{ width: c === 0 ? '28%' : `${12 + ((r + c) % 3) * 6}%` }}
            />
          ))}
        </div>
      ))}
    </div>
  )
}
