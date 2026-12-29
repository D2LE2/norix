export type LightLevel = 'ok' | 'warn' | 'urgent'

/** The light behind Home and the page of a node (#733). The page must also say it with words. */
export function Light({ level }: { level?: LightLevel }) {
  return <div className="nx-light" data-level={level} aria-hidden />
}
