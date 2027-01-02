import { useState } from 'react'
import { useLocale } from '../i18n'
import '../i18n/usage'
import { nearestPoint, sparkLines, type SparkPoint } from '../lib/spark'

/** One measure during a time, with one line. The pointer or the arrow keys show the value of a moment. */
export function UsageChart({ label, period, value, points, peak, max, cap, from, to, gap, format, time, color }: {
  label: string
  /** The time that it shows, in words. */
  period: string
  /** What it is now. */
  value: string
  points: SparkPoint[]
  /** The real highest value, which can be over the average of its point. */
  peak?: SparkPoint | null
  max: number
  /** What the top of the box is. */
  cap: string
  /** In seconds. */
  from: number
  to: number
  gap?: number
  format: (value: number) => string
  time?: (seconds: number) => string
  color: string
}) {
  const { t, locale } = useLocale()
  const [at, setAt] = useState<number | null>(null)
  const { placed, lines } = sparkLines(points, max, from, to, gap)
  const index = at === null ? -1 : placed.findIndex((point) => point.at === at)
  const shown = placed[index]
  const when = time ?? ((seconds: number) => new Date(seconds * 1000).toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' }))
  const highest = peak ? t('usage.highest', { value: format(peak.value), when: when(peak.at) }) : ''

  const move = (step: number) => {
    if (!placed.length) return
    const next = index < 0 ? placed.length - 1 : Math.min(placed.length - 1, Math.max(0, index + step))
    setAt(placed[next].at)
  }

  return (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <span className="text-sm text-fg-dim">{label}</span>
        <span className="text-xl font-[650] tabular-nums" aria-live={shown ? 'polite' : undefined}>
          {shown ? <><span className="text-sm font-normal text-fg-dim">{when(shown.at)}</span> {format(shown.value)}</> : value}
        </span>
      </div>
      {placed.length ? (
        <>
          <span className="text-right text-sm text-fg-faint">{cap}</span>
          <div
            role="img"
            tabIndex={0}
            aria-label={t('usage.chart', { label, period, value, highest })}
            className="relative h-24 touch-pan-y rounded-sm border-y border-t-dashed border-[var(--nx-divider)] outline-none focus-visible:ring-2 focus-visible:ring-ring"
            onPointerMove={(event) => {
              const box = event.currentTarget.getBoundingClientRect()
              const near = nearestPoint(placed, ((event.clientX - box.left) / box.width) * 100)
              if (near >= 0) setAt(placed[near].at)
            }}
            onPointerLeave={() => setAt(null)}
            onBlur={() => setAt(null)}
            onKeyDown={(event) => {
              if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
              event.preventDefault()
              move(event.key === 'ArrowLeft' ? -1 : 1)
            }}
          >
            <svg viewBox="0 0 100 100" preserveAspectRatio="none" className="absolute inset-0 size-full overflow-visible" aria-hidden>
              {lines.map((line) => {
                const path = line.map((point) => `${point.x},${point.y}`).join(' ')
                const last = line[line.length - 1]
                return (
                  <g key={line[0].at}>
                    <polygon points={`${line[0].x},100 ${path} ${last.x},100`} fill={color} opacity={0.12} />
                    {/* A point alone is a dot: the line goes to itself. */}
                    <polyline points={line.length === 1 ? `${path} ${path}` : path} fill="none" stroke={color} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
                  </g>
                )
              })}
            </svg>
            {shown ? (
              <>
                <span className="pointer-events-none absolute inset-y-0 w-px bg-[var(--nx-fg-faint)]" style={{ left: `${shown.x}%` }} />
                <span className="pointer-events-none absolute size-2 -translate-x-1/2 -translate-y-1/2 rounded-full ring-2 ring-[var(--nx-well)]" style={{ left: `${shown.x}%`, top: `${shown.y}%`, background: color }} />
              </>
            ) : null}
          </div>
          <div className="flex justify-between gap-3 text-sm text-fg-faint">
            <span>{when(from)}</span>
            <span>{t('usage.now')}</span>
          </div>
          {highest ? <p className="text-sm text-fg-dim">{highest}</p> : null}
        </>
      ) : null}
    </div>
  )
}
