import '../../../shared/i18n/sandboxes'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import type { Sandbox } from '../../../gen/v1/sandbox_pb'
import { useLocale } from '../../../shared/i18n'
import { sessionStore } from '../../auth/services/session'
import { useTerminal } from '../../nodes/components/use-terminal'

/** The same terminal comes back after a reload, with what its program wrote. */
function sessionOf(id: string) {
  const key = `norix-terminal-${id}`
  const known = window.localStorage.getItem(key)
  if (known) return known
  const made = `panel-${Array.from(crypto.getRandomValues(new Uint8Array(8)), (byte) => byte.toString(16).padStart(2, '0')).join('')}`
  window.localStorage.setItem(key, made)
  return made
}

type State = { step: 'opening' | 'open' | 'ended' } | { step: 'failed'; reason: string }

/** Opens by itself (#415). With a coding agent, the first time its installation is seen here (#647). */
export function SandboxTerminal({ sandbox, onChanged }: { sandbox: Sandbox; onChanged: () => void }) {
  const { t, apiError } = useLocale()
  const [state, setState] = useState<State>({ step: 'opening' })
  const socket = useRef<WebSocket | null>(null)
  const send = (data: string | Uint8Array<ArrayBuffer>) => {
    if (socket.current?.readyState === WebSocket.OPEN) socket.current.send(data)
  }
  const { box, term } = useTerminal({
    label: t('sandboxes.term.label', { name: sandbox.name }),
    onInput: (data) => send(new TextEncoder().encode(data)),
    onSize: ({ cols, rows }) => send(JSON.stringify({ columns: cols, rows })),
    onLeave: () => {
      const ws = socket.current
      socket.current = null
      ws?.close()
    },
  })

  const connect = useCallback(() => {
    const terminal = term.current
    if (!terminal) return
    terminal.reset()
    setState({ step: 'opening' })
    const url = new URL(`/api/sandboxes/${encodeURIComponent(sandbox.id)}/terminal`, window.location.href)
    url.protocol = url.protocol.replace('http', 'ws')
    const ws = new WebSocket(url, ['norix-terminal', `bearer.${sessionStore.getToken() ?? ''}`])
    ws.binaryType = 'arraybuffer'
    socket.current = ws
    let ended = false
    ws.onopen = () => ws.send(JSON.stringify({ columns: terminal.cols, rows: terminal.rows, session: sessionOf(sandbox.id) }))
    ws.onmessage = ({ data }) => {
      if (socket.current !== ws) return
      if (typeof data !== 'string') return terminal.write(new Uint8Array(data as ArrayBuffer))
      const note = JSON.parse(data) as { session?: string; exit?: number; error?: string }
      if (note.session !== undefined) {
        setState({ step: 'open' })
        terminal.focus()
        onChanged()
        return
      }
      ended = true
      setState(note.error === undefined ? { step: 'ended' } : { step: 'failed', reason: apiError(note.error) })
      onChanged()
    }
    ws.onclose = () => {
      if (socket.current !== ws) return
      socket.current = null
      if (!ended) setState({ step: 'failed', reason: t('sandboxes.term.lost') })
    }
  }, [sandbox.id, term, apiError, t, onChanged])

  // Once: a new language or a new state of the sandbox does not open it again.
  const first = useRef(connect)
  useEffect(() => {
    const timer = window.setTimeout(() => first.current())
    return () => window.clearTimeout(timer)
  }, [])

  return (
    <div className="flex min-w-0 flex-col gap-4">
      {sandbox.agentPending ? <p className="text-sm text-fg-dim">{t('sandboxes.term.installs')}</p> : null}
      <div ref={box} data-testid="sandbox-terminal" className="h-[max(320px,calc(100dvh-20rem))] overflow-hidden rounded-2xl border border-[var(--nx-card-border)] bg-[#0b1220] p-3" />
      <div className="flex min-h-10 flex-wrap items-center gap-4 text-sm">
        {state.step === 'failed' ? <p role="alert" className="text-err [overflow-wrap:anywhere]">{state.reason}</p> : null}
        {state.step === 'ended' || state.step === 'opening' ? <p role="status" className="text-fg-dim">{t(state.step === 'ended' ? 'sandboxes.term.ended' : 'sandboxes.term.connecting')}</p> : null}
        {state.step === 'failed' || state.step === 'ended' ? <Button type="button" variant="outline" onClick={connect}>{t(state.step === 'failed' ? 'sandboxes.term.retry' : 'sandboxes.term.again')}</Button> : null}
      </div>
    </div>
  )
}
