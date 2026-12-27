import { useState } from 'react'
import { useLocale } from '../../../shared/i18n'
import { nearestPoint, sparkLines, type SparkPoint } from '../lib/spark'

/** The last hour of one measure. The pointer or the arrow keys show the value of a minute. */
export function Spark({ label, value, points, max, now, format, color }: {
  label: string
  /** What it is now. */
  value: string
  points: SparkPoint[]
  max: number
  /** When the data arrived, in seconds. */
  now: number
  format: (value: number) => string
  color: string
}) {
  const { t } = useLocale()
  const [at, setAt] = useState<number | null>(null)
  const { placed, lines } = sparkLines(points, max, now)
  const index = at === null ? -1 : placed.findIndex((point) => point.at === at)
  const shown = placed[index]
  const highest = placed.length ? format(Math.max(...placed.map((point) => point.value))) : ''
  const time = (seconds: number) => new Date(seconds * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })

  const move = (step: number) => {
    if (!placed.length) return
    const next = index < 0 ? placed.length - 1 : Math.min(placed.length - 1, Math.max(0, index + step))
    setAt(placed[next].at)
  }

  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <span className="text-sm text-fg-dim">{label}</span>
        <span className="text-sm font-medium tabular-nums" aria-live={shown ? 'polite' : undefined}>
          {shown ? <><span className="font-normal text-fg-dim">{time(shown.at)}</span> {format(shown.value)}</> : value}
        </span>
      </div>
      {placed.length ? (
        <>
          <div
            role="img"
            tabIndex={0}
            aria-label={t('metrics.chart', { label, value, highest })}
            className="relative h-14 touch-pan-y rounded-sm border-b border-[var(--nx-divider)] outline-none focus-visible:ring-2 focus-visible:ring-ring"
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
                    {/* A minute alone is a dot: the line goes to itself. */}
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
          <div className="flex justify-between gap-3 text-xs text-fg-faint">
            <span>{t('time.hours', { n: 1 })}</span>
            <span>{t('metrics.highest', { value: highest })}</span>
          </div>
        </>
      ) : null}
    </div>
  )
}
