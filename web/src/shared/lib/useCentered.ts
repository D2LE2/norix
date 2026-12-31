import { useEffect, useRef } from 'react'

/** On a phone a row of sections is wider than the screen: it starts at the one that is open (#320). */
export function useCentered(open: string, count: number) {
  const row = useRef<HTMLElement>(null)
  useEffect(() => {
    const list = row.current?.firstElementChild
    if (!list) return
    // Again when its width changes: the font of the panel can arrive later.
    const observer = new ResizeObserver(() => {
      const item = row.current?.querySelector<HTMLElement>('[aria-current]')
      if (row.current && item) row.current.scrollLeft = item.offsetLeft - (row.current.clientWidth - item.offsetWidth) / 2
    })
    observer.observe(list)
    return () => observer.disconnect()
  }, [open, count])
  return row
}
