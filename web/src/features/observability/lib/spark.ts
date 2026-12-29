export type SparkPoint = { at: number; value: number }

const HOUR = 3600
/** Two points further apart than this have a gap between them: the node did not report. */
const GAP = 150

/** Places the points of the last hour in a box of 100 × 100, and joins them in lines without the gaps. */
export function sparkLines(points: SparkPoint[], max: number, now: number) {
  const placed = points
    .filter((point) => point.at >= now - HOUR)
    .map((point) => ({
      ...point,
      x: Math.min(100, ((point.at - (now - HOUR)) / HOUR) * 100),
      y: 100 - Math.min(1, Math.max(0, max > 0 ? point.value / max : 0)) * 100,
    }))
  const lines: (typeof placed)[] = []
  placed.forEach((point, index) => {
    if (index === 0 || point.at - placed[index - 1].at > GAP) lines.push([])
    lines[lines.length - 1].push(point)
  })
  return { placed, lines }
}

/** The point that is nearest to a place of the box, from 0 to 100. */
export function nearestPoint<T extends { x: number }>(points: T[], x: number): number {
  let best = -1
  points.forEach((point, index) => {
    if (best < 0 || Math.abs(point.x - x) < Math.abs(points[best].x - x)) best = index
  })
  return best
}
