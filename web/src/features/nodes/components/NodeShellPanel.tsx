import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { Loader2Icon, TerminalSquare } from 'lucide-react'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { getNodeShellFeatures, openNodeShell } from '../services/nodes-api'
import { sessionStore } from '../../auth/services/session'
import { useLocale } from '../../../shared/i18n'

type ShellPanelProps = { nodeId: string; workloadId?: string; mode: 'host' | 'workload' }

/** What the panel says when the node is not there; the rest comes from the node. */
const REASONS: Record<string, 'nodes.shell.noAgent' | 'nodes.shell.agentGone'> = {
  no_agent: 'nodes.shell.noAgent',
  agent_gone: 'nodes.shell.agentGone',
}

function encode(text: string): string {
  return btoa(Array.from(new TextEncoder().encode(text), (byte) => String.fromCharCode(byte)).join(''))
}

function decode(data: string): Uint8Array {
  return Uint8Array.from(atob(data), (char) => char.charCodeAt(0))
}

/**
 * Interactive PTY via CP shell hub (#196 / ADR-006).
 * - mode=host → Nodes detail (opt-in NORIX_NODE_HOST_SHELL + confirm)
 * - mode=workload → Application detail (docker exec; node from assignment)
 */
export function NodeShellPanel({ nodeId, workloadId = '', mode }: ShellPanelProps) {
  const { t } = useLocale()
  const [enabled, setEnabled] = useState<boolean | null>(null)
  const [hostEnabled, setHostEnabled] = useState(false)

  useEffect(() => {
    void getNodeShellFeatures()
      .then((f) => {
        setEnabled(f.enabled)
        setHostEnabled(f.hostShellEnabled)
      })
      .catch(() => setEnabled(false))
  }, [])

  if (enabled === null) {
    return (
      <div className="flex items-center gap-2 text-sm text-muted-foreground">
        <Loader2Icon className="size-4 animate-spin" />
        {t('common.loading')}
      </div>
    )
  }

  if (!enabled) {
    return (
      <Alert>
        <TerminalSquare />
        <AlertTitle>{t('nodes.shell.disabledTitle')}</AlertTitle>
        <AlertDescription>{t('nodes.shell.disabledDesc')}</AlertDescription>
      </Alert>
    )
  }

  if (mode === 'host' && !hostEnabled) {
    return (
      <Alert>
        <TerminalSquare />
        <AlertTitle>{t('nodes.shell.hostDisabledTitle')}</AlertTitle>
        <AlertDescription>{t('nodes.shell.hostDisabledDesc')}</AlertDescription>
      </Alert>
    )
  }

  if (mode === 'workload' && !nodeId) {
    return (
      <Alert>
        <TerminalSquare />
        <AlertTitle>{t('nodes.shell.noNodeTitle')}</AlertTitle>
        <AlertDescription>{t('nodes.shell.noNodeDesc')}</AlertDescription>
      </Alert>
    )
  }

  if (mode === 'workload' && !workloadId) {
    return (
      <Alert>
        <TerminalSquare />
        <AlertTitle>{t('nodes.shell.noWorkloadTitle')}</AlertTitle>
        <AlertDescription>{t('nodes.shell.noWorkloadDesc')}</AlertDescription>
      </Alert>
    )
  }

  return <ShellTerminal nodeId={nodeId} workloadId={workloadId} mode={mode} />
}

function ShellTerminal({ nodeId, workloadId, mode }: ShellPanelProps) {
  const { t, apiError } = useLocale()
  const box = useRef<HTMLDivElement | null>(null)
  const term = useRef<Terminal | null>(null)
  const socket = useRef<WebSocket | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [connected, setConnected] = useState(false)
  const [hostConfirmOpen, setHostConfirmOpen] = useState(false)

  function send(frame: Record<string, unknown>) {
    if (socket.current?.readyState === WebSocket.OPEN) socket.current.send(JSON.stringify(frame))
  }
  const onInput = useEffectEvent((data: string) => send({ type: 'stdin', data: encode(data) }))
  const onSize = useEffectEvent((size: { cols: number; rows: number }) => send({ type: 'resize', ...size }))

  useEffect(() => {
    const terminal = new Terminal({
      cursorBlink: true,
      fontSize: 14,
      theme: { background: '#0b1220', foreground: '#e2e8f0' },
    })
    const fit = new FitAddon()
    terminal.loadAddon(fit)
    terminal.open(box.current!)
    terminal.onData((data) => onInput(data))
    terminal.onResize((size) => onSize(size))
    const observer = new ResizeObserver(() => fit.fit())
    observer.observe(box.current!)
    term.current = terminal
    return () => {
      observer.disconnect()
      // Leaving the page closes the shell in the node.
      const ws = socket.current
      socket.current = null
      ws?.close()
      terminal.dispose()
    }
  }, [])

  useEffect(() => {
    term.current?.textarea?.setAttribute('aria-label', t('application.menu.terminal'))
  }, [t])

  async function connectSession() {
    const terminal = term.current!
    const say = (text: string) => terminal.writeln(`\r\n\x1b[36m${text}\x1b[0m`)
    setError('')
    setBusy(true)
    try {
      const opened = await openNodeShell({ nodeId, workloadId, mode, cols: terminal.cols, rows: terminal.rows })
      if (term.current !== terminal || !box.current) return
      const token = sessionStore.getToken()
      if (!token) throw new Error(t('nodes.signIn'))
      const url = new URL(opened.websocketPath, window.location.href)
      url.protocol = url.protocol.replace('http', 'ws')
      const ws = new WebSocket(url, ['norix-shell', `bearer.${token}`])
      socket.current = ws
      let ended = false
      ws.onopen = () => {
        setConnected(true)
        say(t('nodes.shell.waiting'))
      }
      ws.onmessage = (event) => {
        if (socket.current !== ws) return
        const frame = JSON.parse(String(event.data)) as { type: string; data?: string; message?: string }
        if (frame.type === 'stdout') terminal.write(decode(frame.data ?? ''))
        else if (frame.type === 'ready') {
          terminal.reset()
          terminal.focus()
          // The size can have changed since the session was opened.
          send({ type: 'resize', cols: terminal.cols, rows: terminal.rows })
        } else {
          ended = true
          const message = frame.message ?? ''
          if (frame.type === 'exit') say(t('nodes.shell.ended'))
          else setError(REASONS[message] ? t(REASONS[message]) : t('nodes.shell.failed', { reason: message }))
        }
      }
      ws.onclose = () => {
        if (socket.current !== ws) return
        socket.current = null
        setConnected(false)
        if (!ended) setError(t('nodes.shell.lost'))
      }
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  function onConnectClick() {
    if (mode === 'host') setHostConfirmOpen(true)
    else void connectSession()
  }

  function onDisconnect() {
    const ws = socket.current
    socket.current = null
    ws?.close()
    setConnected(false)
    term.current?.writeln(`\r\n\x1b[36m${t('nodes.shell.ended')}\x1b[0m`)
  }

  return (
    <div className="flex flex-col gap-4">
      <Alert>
        <AlertDescription>
          {mode === 'host' ? t('nodes.shell.hostWarning') : t('nodes.shell.workloadWarning')}
        </AlertDescription>
      </Alert>
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      <div className="flex flex-wrap gap-2">
        {!connected ? (
          <Button type="button" size="sm" disabled={busy} onClick={onConnectClick}>
            {busy ? <Loader2Icon className="size-4 animate-spin" /> : null}
            {t('nodes.shell.connect')}
          </Button>
        ) : (
          <Button type="button" size="sm" variant="outline" onClick={onDisconnect}>
            {t('nodes.shell.disconnect')}
          </Button>
        )}
      </div>
      <div
        ref={box}
        className="h-[min(60vh,480px)] min-h-[280px] overflow-hidden rounded-lg border bg-[#0b1220] p-2"
        data-testid={mode === 'host' ? 'node-shell-terminal' : 'workload-shell-terminal'}
      />

      <AlertDialog open={hostConfirmOpen} onOpenChange={setHostConfirmOpen}>
        <AlertDialogContent
          onCloseAutoFocus={(event) => {
            if (!busy && !connected) return
            // Not the button: it says “Disconnect” now, and the next key would press it.
            event.preventDefault()
            term.current?.focus()
          }}
        >
          <AlertDialogHeader>
            <AlertDialogTitle>{t('nodes.shell.hostConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('nodes.shell.hostConfirmDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setHostConfirmOpen(false)
                void connectSession()
              }}
            >
              {t('nodes.shell.hostConfirmAction')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
