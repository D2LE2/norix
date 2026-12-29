import { useState } from 'react'
import { Search } from 'lucide-react'
import { Input } from '@/components/ui/input'
import { useLocale } from '../i18n'
import { plain } from '../lib/format'
import { paginate, Pagination } from './Pagination'

/** With fewer rows, the search only takes room. */
const SEARCH_FROM = 6

/** Search and pages for a list that the API returns whole (#316). `text` is what the search looks at. */
export function useList<T>(items: T[], text: (item: T) => string, label: string) {
  const { t } = useLocale()
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(0)
  const [pageSize, setPageSize] = useState(25)
  const wanted = plain(query.trim())
  const found = wanted ? items.filter((item) => plain(text(item)).includes(wanted)) : items
  // The list changes while someone looks at it: the last page can disappear.
  const current = Math.min(page, Math.max(0, Math.ceil(found.length / pageSize) - 1))

  return {
    shown: paginate(found, current, pageSize),
    search:
      items.length >= SEARCH_FROM || query ? (
        <label className="relative block max-w-md">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-fg-faint" aria-hidden />
          <Input
            type="search"
            className="pl-10"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value)
              setPage(0)
            }}
            aria-label={label}
            placeholder={label}
          />
        </label>
      ) : null,
    pages: (
      <Pagination
        page={current}
        pageSize={pageSize}
        total={found.length}
        onPageChange={setPage}
        onPageSizeChange={(size) => {
          setPageSize(size)
          setPage(0)
        }}
      />
    ),
    nothing: found.length ? null : (
      <p className="text-sm text-fg-dim" role="status">
        {t('ui.noResults')}
      </p>
    ),
  }
}
