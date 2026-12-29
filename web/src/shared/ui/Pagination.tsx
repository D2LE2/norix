import { ChevronLeft, ChevronRight } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useLocale } from '../i18n'

/** Table footer: "1–10 of 134", page size, prev/next. Hidden when one page fits. */
export function Pagination({
  page,
  pageSize,
  total,
  onPageChange,
  onPageSizeChange,
  sizes = [10, 25, 50],
}: {
  page: number
  pageSize: number
  total: number
  onPageChange: (page: number) => void
  onPageSizeChange?: (size: number) => void
  sizes?: number[]
}) {
  const { t } = useLocale()
  if (total <= sizes[0] && page === 0) return null
  const from = total === 0 ? 0 : page * pageSize + 1
  const to = Math.min(total, (page + 1) * pageSize)
  const last = Math.max(0, Math.ceil(total / pageSize) - 1)
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--nx-divider)] px-(--nx-pad) py-3 text-xs text-fg-faint">
      <div className="flex items-center gap-3">
        <span>{t('ui.pageRange', { from, to, total })}</span>
        {onPageSizeChange ? (
          <label className="flex items-center gap-2">
            <span className="sr-only">{t('ui.pageSize')}</span>
            <select
              className="h-(--nx-control-height) rounded-lg border border-[var(--nx-control-border)] bg-[var(--nx-control)] px-2 text-xs text-fg"
              value={pageSize}
              onChange={(event) => onPageSizeChange(Number(event.target.value))}
            >
              {sizes.map((size) => (
                <option key={size} value={size}>
                  {t('ui.perPage', { n: size })}
                </option>
              ))}
            </select>
          </label>
        ) : null}
      </div>
      <div className="flex items-center gap-1">
        <Button type="button" variant="ghost" size="icon-sm" disabled={page <= 0} onClick={() => onPageChange(page - 1)} aria-label={t('ui.prevPage')}>
          <ChevronLeft aria-hidden />
        </Button>
        <Button type="button" variant="ghost" size="icon-sm" disabled={page >= last} onClick={() => onPageChange(page + 1)} aria-label={t('ui.nextPage')}>
          <ChevronRight aria-hidden />
        </Button>
      </div>
    </div>
  )
}

/** Client-side paging helper for lists the API returns whole. */
export function paginate<T>(items: T[], page: number, pageSize: number): T[] {
  return items.slice(page * pageSize, page * pageSize + pageSize)
}
