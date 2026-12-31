import { useEffect, useEffectEvent, useRef } from 'react'
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'

/** The terminal of the apps, the nodes and the sandboxes. `onLeave` closes its connection. */
export function useTerminal({ label, onInput, onSize, onLeave }: { label: string; onInput: (data: string) => void; onSize: (size: { cols: number; rows: number }) => void; onLeave: () => void }) {
  const box = useRef<HTMLDivElement | null>(null)
  const term = useRef<Terminal | null>(null)
  const input = useEffectEvent(onInput)
  const size = useEffectEvent(onSize)
  const leave = useEffectEvent(onLeave)

  useEffect(() => {
    const terminal = new Terminal({
      cursorBlink: true,
      fontSize: 14,
      theme: { background: '#0b1220', foreground: '#e2e8f0' },
    })
    const fit = new FitAddon()
    terminal.loadAddon(fit)
    terminal.open(box.current!)
    fit.fit()
    terminal.onData((data) => input(data))
    terminal.onResize((now) => size(now))
    const observer = new ResizeObserver(() => fit.fit())
    observer.observe(box.current!)
    term.current = terminal
    return () => {
      observer.disconnect()
      leave()
      terminal.dispose()
    }
  }, [])
  useEffect(() => {
    term.current?.textarea?.setAttribute('aria-label', label)
  }, [label])
  return { box, term }
}
