import { useEffect, useMemo, useRef, useState } from 'react'
import { ArrowDownToLine, Search } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from 'cn'

type Props = {
  text: string
  /** Optional aria label */
  label?: string
  className?: string
  /** Max height class (default max-h-96) */
  maxHeightClass?: string
  emptyMessage?: string
  loading?: boolean
}

/** GitHub-style mono log panel with sticky toolbar (#227). */
export function LogViewer({
  text,
  label = 'Logs',
  className,
  maxHeightClass = 'max-h-96',
  emptyMessage = 'No log lines yet.',
  loading = false,
}: Props) {
  const [query, setQuery] = useState('')
  const [follow, setFollow] = useState(true)
  const preRef = useRef<HTMLPreElement>(null)

  const filtered = useMemo(() => {
    const raw = text || ''
    if (!query.trim()) return raw
    const q = query.trim().toLowerCase()
    return raw
      .split('\n')
      .filter((line) => line.toLowerCase().includes(q))
      .join('\n')
  }, [text, query])

  useEffect(() => {
    if (!follow || !preRef.current) return
    preRef.current.scrollTop = preRef.current.scrollHeight
  }, [filtered, follow])

  return (
    <div className={cn('overflow-hidden rounded-lg border bg-card', className)} aria-label={label}>
      <div className="sticky top-0 z-10 flex flex-wrap items-center gap-2 border-b bg-muted/40 px-2 py-1.5">
        <Search className="size-3.5 text-muted-foreground" aria-hidden />
        <Input
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Filter logs…"
          className="h-7 max-w-xs flex-1 font-mono text-xs"
          aria-label="Filter logs"
        />
        <Button
          type="button"
          size="sm"
          variant={follow ? 'default' : 'secondary'}
          onClick={() => setFollow((v) => !v)}
          title="Auto-scroll to latest"
        >
          <ArrowDownToLine data-icon="inline-start" />
          {follow ? 'Following' : 'Follow'}
        </Button>
      </div>
      <pre
        ref={preRef}
        className={cn(
          'overflow-auto bg-muted/20 p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words',
          maxHeightClass,
        )}
        onScroll={(e) => {
          const el = e.currentTarget
          const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 24
          if (!atBottom && follow) setFollow(false)
        }}
      >
        {loading && !filtered ? 'Loading logs…' : filtered || emptyMessage}
      </pre>
    </div>
  )
}
