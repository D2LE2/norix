import { useLayoutEffect, useSyncExternalStore, type ReactNode } from 'react'
import type { LucideIcon } from 'lucide-react'

export type ResourceMenuItem = {
  to: string
  label: string
  icon: LucideIcon
  /** Match the path exactly (default true for the first item of a resource). */
  end?: boolean
  /** Small trailing marker (count, status dot). */
  badge?: ReactNode
  /** In-page sections shown under the item while it is current (Coolify "General" anchors). */
  children?: { to: string; label: string }[]
}

export type ResourceMenuGroup = {
  label?: string
  items: ResourceMenuItem[]
}

export type Crumb = {
  label: string
  to?: string
  /** Sibling resources for the ⌃⌄ switcher next to the crumb. */
  switcher?: { label: string; to: string; current?: boolean }[]
}

/**
 * What a resource page (application, database, node, domain, project…) tells the
 * shell. Coolify-style: the sidebar swaps to `menu`, the top bar shows identity,
 * status and `actions`; below `xl` the page renders its own in-flow header.
 */
export type ResourceChrome = {
  /** Stable identity; the sidebar re-opens the resource menu when it changes. */
  id: string
  name: string
  /** e.g. "Application", "Database" (localised). */
  kind?: string
  status?: string
  statusLabel?: string
  actions?: ReactNode
  crumbs?: Crumb[]
  menu?: {
    /** Label of the menu one depth lower (default: Dashboard). */
    backLabel?: string
    groups: ResourceMenuGroup[]
  }
}

let current: ResourceChrome | null = null
const listeners = new Set<() => void>()

function emit() {
  for (const listener of listeners) listener()
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function setResourceChrome(next: ResourceChrome | null) {
  current = next
  emit()
}

/** Shell components read the active chrome (sidebar, top bar). */
export function useActiveResourceChrome() {
  return useSyncExternalStore(subscribe, () => current, () => null)
}

/**
 * Pages register their chrome. Pass `null` while data is loading. The store is
 * external, so updating it does not re-render the page itself (no render loop).
 */
export function useResourceChrome(chrome: ResourceChrome | null) {
  useLayoutEffect(() => {
    setResourceChrome(chrome)
  })
  useLayoutEffect(() => () => setResourceChrome(null), [])
}
