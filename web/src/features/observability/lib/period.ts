export const PERIODS = ['hour', 'day', 'week'] as const
export type Period = (typeof PERIODS)[number]

/** The period of the address. One that does not exist is the last hour. */
export const readPeriod = (text: string | null): Period => PERIODS.find((period) => period === text) ?? 'hour'

/** In seconds. */
export const PERIOD_LONG: Record<Period, number> = { hour: 3600, day: 86_400, week: 7 * 86_400 }

/** Two points further apart than this have a gap. The minutes of a node are not exact. */
export const gapOf = (step: number) => Math.max(150, step * 1.5)

/** The times without data between two points, the last ones: from the end of a point to the start of the next one. */
export function gaps(points: { at: number }[], step: number) {
  return points
    .flatMap((point, index) => (index && point.at - points[index - 1].at > gapOf(step) ? [{ from: points[index - 1].at + step, to: point.at }] : []))
    .slice(-3)
}

/** Where the data starts, when it is later than the period: Norix did not keep it before. */
export function dataStart(nodes: { points: { at: number }[] }[], from: number, step: number) {
  const first = Math.min(...nodes.flatMap((node) => node.points.slice(0, 1).map((point) => point.at)))
  return Number.isFinite(first) && first - from > 2 * step ? first : undefined
}

/** In the time zone of the browser. The day goes only when it is not today. */
export function moment(seconds: number, now: number, period: Period, locale: string, yesterday: (time: string) => string) {
  const date = new Date(seconds * 1000)
  const time = date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })
  if (period === 'hour' || date.toDateString() === new Date(now * 1000).toDateString()) return time
  if (period === 'day') return yesterday(time)
  return `${date.toLocaleDateString(locale, { weekday: 'long' })}, ${time}`
}
