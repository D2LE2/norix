/** How Norix knows that the app works (control-plane/internal/db/probes.go). */
type Probe = { type?: string; path?: string } & Record<string, unknown>
type Spec = { readiness?: Probe; liveness?: Probe }

/** A page, the port, nothing, or a text for what the form does not cover. */
export type HealthKind = 'http' | 'tcp' | 'none' | 'custom'

const DEFAULT: Spec = { readiness: { type: 'http', path: '/' }, liveness: { type: 'none' } }

function parse(json: string): Spec | null {
  try {
    const spec = JSON.parse(json || '{}') as Spec
    if (!spec || typeof spec !== 'object') return null
    return Object.keys(spec).length ? spec : DEFAULT
  } catch {
    return null
  }
}

export function readHealth(json: string): { check: HealthKind; path: string } {
  const spec = parse(json)
  const type = spec?.readiness?.type || 'none'
  if (!spec || !['http', 'tcp', 'none'].includes(type) || !['none', undefined, ''].includes(spec.liveness?.type)) return { check: 'custom', path: '/' }
  return { check: type as HealthKind, path: spec.readiness?.path || '/' }
}

/** Changes what the form shows, and keeps the times that somebody wrote before. */
export function writeHealth(json: string, check: Exclude<HealthKind, 'custom'>, path: string): string {
  const spec = parse(json) ?? DEFAULT
  const { path: _path, command: _command, ...rest } = spec.readiness ?? {}
  const readiness = check === 'none' ? { type: 'none' } : { ...rest, type: check, ...(check === 'http' ? { path: path || '/' } : {}) }
  return JSON.stringify({ readiness, liveness: { type: 'none' } })
}
