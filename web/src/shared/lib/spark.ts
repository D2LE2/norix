export type SparkPoint = { at: number; value: number }

/** Two minutes further apart than this have a gap between them: nobody measured. */
export const MINUTE_GAP = 150

/** Places the points of a time in a box of 100 × 100, and joins them in lines without the gaps. */
export function sparkLines(points: SparkPoint[], max: number, from: number, to: number, gap = MINUTE_GAP) {
  const placed = points
    .filter((point) => point.at >= from)
    .map((point) => ({
      ...point,
      x: Math.min(100, ((point.at - from) / (to - from)) * 100),
      y: 100 - Math.min(1, Math.max(0, max > 0 ? point.value / max : 0)) * 100,
    }))
  const lines: (typeof placed)[] = []
  placed.forEach((point, index) => {
    if (index === 0 || point.at - placed[index - 1].at > gap) lines.push([])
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
