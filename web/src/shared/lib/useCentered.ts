import { useEffect, useRef } from 'react'

/** On a phone a row of sections is wider than the screen: it starts at the one that is open (#320). */
export function useCentered(open: string, count: number) {
  const row = useRef<HTMLElement>(null)
  useEffect(() => {
    const center = () => {
      const item = row.current?.querySelector<HTMLElement>('[aria-current]')
      if (row.current && item) row.current.scrollLeft = item.offsetLeft - (row.current.clientWidth - item.offsetWidth) / 2
    }
    center()
    // With the font of the panel the sections have another width.
    void document.fonts.ready.then(center)
  }, [open, count])
  return row
}
