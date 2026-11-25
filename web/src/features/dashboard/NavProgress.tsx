import { useEffect, useRef, useState } from 'react'
import { useLocation } from 'react-router-dom'
import './nav-progress.css'

function prefersReducedMotion() {
  if (typeof window === 'undefined') return false
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

type Phase = 'hidden' | 'active' | 'complete' | 'fading'

export function NavProgress() {
  const location = useLocation()
  const [phase, setPhase] = useState<Phase>('hidden')
  const [width, setWidth] = useState(0)
  const timersRef = useRef<number[]>([])
  const skipNextRef = useRef(true)
  const locationKey = `${location.pathname}${location.search}${location.hash}`

  useEffect(() => {
    const clearTimers = () => {
      for (const id of timersRef.current) window.clearTimeout(id)
      timersRef.current = []
    }

    if (skipNextRef.current) {
      skipNextRef.current = false
      return clearTimers
    }

    const reduced = prefersReducedMotion()
    clearTimers()
    setPhase('active')
    setWidth(reduced ? 100 : 14)

    if (!reduced) {
      timersRef.current.push(
        window.setTimeout(() => setWidth(42), 90),
        window.setTimeout(() => setWidth(68), 200),
        window.setTimeout(() => setWidth(86), 340),
      )
    }

    const settleDelay = reduced ? 0 : 48
    timersRef.current.push(
      window.setTimeout(() => {
        setWidth(100)
        setPhase('complete')
        const fadeMs = reduced ? 16 : 220
        timersRef.current.push(
          window.setTimeout(() => {
            setPhase('fading')
            timersRef.current.push(
              window.setTimeout(() => {
                setPhase('hidden')
                setWidth(0)
              }, reduced ? 0 : 200),
            )
          }, fadeMs),
        )
      }, settleDelay + (reduced ? 0 : 80)),
    )

    return clearTimers
  }, [locationKey])

  if (phase === 'hidden') return null

  const className = [
    'nav-progress',
    phase === 'complete' || phase === 'fading' ? 'nav-progress--complete' : '',
    phase === 'fading' ? 'nav-progress--fading' : '',
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <div className={className} role="presentation" aria-hidden>
      <div className="nav-progress__bar" style={{ width: `${width}%` }} />
    </div>
  )
}