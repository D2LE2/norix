import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { useLocation } from 'react-router-dom'
import { loadingBus } from '../../shared/lib/loading'
import './nav-progress.css'

function prefersReducedMotion() {
  if (typeof window === 'undefined') return false
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

type Phase = 'hidden' | 'active' | 'complete'

/**
 * GitHub-style top bar (#295): starts on navigation, stays while the page's
 * primary RPCs run (loadingBus), completes when they settle. Reduced motion:
 * no trickle animation, the bar just appears and disappears.
 */
export function NavProgress() {
  const location = useLocation()
  const pending = useSyncExternalStore(loadingBus.subscribe, loadingBus.pending, () => 0)
  const [phase, setPhase] = useState<Phase>('hidden')
  const [width, setWidth] = useState(0)
  const timers = useRef<number[]>([])
  const first = useRef(true)
  const key = `${location.pathname}${location.search}`

  const clear = () => {
    for (const id of timers.current) window.clearTimeout(id)
    timers.current = []
  }

  useEffect(() => {
    loadingBus.markNavigation()
    if (first.current) {
      first.current = false
      return
    }
    clear()
    setPhase('active')
    setWidth(prefersReducedMotion() ? 70 : 12)
    if (!prefersReducedMotion()) {
      timers.current.push(
        window.setTimeout(() => setWidth(38), 80),
        window.setTimeout(() => setWidth(62), 260),
        window.setTimeout(() => setWidth(80), 700),
        window.setTimeout(() => setWidth(90), 1600),
      )
    }
    // If nothing was requested, finish quickly.
    timers.current.push(window.setTimeout(() => setPhase((p) => (p === 'active' && loadingBus.pending() === 0 ? 'complete' : p)), 220))
    return clear
  }, [key])

  useEffect(() => {
    if (phase === 'active' && pending === 0) {
      const id = window.setTimeout(() => setPhase('complete'), 60)
      return () => window.clearTimeout(id)
    }
    return undefined
  }, [pending, phase])

  useEffect(() => {
    if (phase !== 'complete') return undefined
    clear()
    setWidth(100)
    const id = window.setTimeout(() => {
      setPhase('hidden')
      setWidth(0)
    }, prefersReducedMotion() ? 0 : 320)
    return () => window.clearTimeout(id)
  }, [phase])

  if (phase === 'hidden') return null
  return (
    <div className={`nav-progress${phase === 'complete' ? ' nav-progress--complete' : ''}`} role="presentation" aria-hidden>
      <div className="nav-progress__bar" style={{ width: `${width}%` }} />
    </div>
  )
}
