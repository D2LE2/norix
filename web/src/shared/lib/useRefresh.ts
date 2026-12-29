import { useEffect } from 'react'

/** Runs `refresh` now and then every `ms` while the tab is visible. `refresh` must be stable. */
export function useRefresh(refresh: () => Promise<void>, ms: number) {
  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    const timer = window.setInterval(() => {
      if (!document.hidden) void refresh()
    }, ms)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
    }
  }, [refresh, ms])
}
