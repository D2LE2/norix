import { useEffect, useRef, useState } from 'react'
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
import { closeNodeShell, getNodeShellFeatures, openNodeShell } from '../services/nodes-api'
import { sessionStore } from '../../auth/services/session'
import { useLocale } from '../../../shared/i18n'

function wsBase(): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${window.location.host}`
}

/**
 * Interactive PTY via CP shell hub (#196 / ADR-006).
 * - mode=host → Nodes detail (opt-in NORIX_NODE_HOST_SHELL + confirm)
 * - mode=workload → Application detail (docker exec; node from assignment)
 */
export function NodeShellPanel({
  nodeId,
  workloadId = '',
  mode,
}: {
  nodeId: string
  workloadId?: string
  mode: 'host' | 'workload'
}) {
  const { t } = useLocale()
  const termRef = useRef<HTMLDivElement | null>(null)
  const term = useRef<Terminal | null>(null)
  const fit = useRef<FitAddon | null>(null)
  const socket = useRef<WebSocket | null>(null)
  const sessionId = useRef('')
  const [enabled, setEnabled] = useState<boolean | null>(null)
  const [hostEnabled, setHostEnabled] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [connected, setConnected] = useState(false)
  const [hostConfirmOpen, setHostConfirmOpen] = useState(false)

  useEffect(() => {
    void getNodeShellFeatures()
      .then((f) => {
        setEnabled(f.enabled)
        setHostEnabled(f.hostShellEnabled)
      })
      .catch(() => setEnabled(false))
  }, [])

  useEffect(() => {
    if (!termRef.current || term.current) return
    const terminal = new Terminal({
      cursorBlink: true,
      fontSize: 13,
      theme: { background: '#0b1220', foreground: '#e2e8f0' },
    })
    const fitAddon = new FitAddon()
    terminal.loadAddon(fitAddon)
    terminal.open(termRef.current)
    fitAddon.fit()
    term.current = terminal
    fit.current = fitAddon
    const onResize = () => fitAddon.fit()
    window.addEventListener('resize', onResize)
    return () => {
      window.removeEventListener('resize', onResize)
      terminal.dispose()
      term.current = null
    }
  }, [])

  async function connectSession() {
    setError('')
    setBusy(true)
    try {
      const opened = await openNodeShell({
        nodeId,
        workloadId: mode === 'workload' ? workloadId : '',
        mode,
        cols: term.current?.cols ?? 80,
        rows: term.current?.rows ?? 24,
      })
      sessionId.current = opened.sessionId
      const token = sessionStore.getToken()
      if (!token) throw new Error('Not signed in')
      const url = `${wsBase()}${opened.websocketPath}&access_token=${encodeURIComponent(token)}`
      const ws = new WebSocket(url)
      socket.current = ws
      ws.onopen = () => {
        setConnected(true)
        term.current?.writeln('\r\n\x1b[32mconnected\x1b[0m — waiting for agent…')
        term.current?.onData((data) => {
          if (ws.readyState === WebSocket.OPEN) {
            ws.send(JSON.stringify({
              type: 'stdin',
              session_id: sessionId.current,
              data: btoa(unescape(encodeURIComponent(data))),
            }))
          }
        })
      }
      ws.onmessage = (ev) => {
        try {
          const frame = JSON.parse(String(ev.data)) as {
            type: string
            data?: string
            message?: string
          }
          if (frame.type === 'stdout' || frame.type === 'stderr') {
            if (frame.data) {
              term.current?.write(atob(frame.data))
            }
          } else if (frame.type === 'ready') {
            term.current?.writeln('\r\n\x1b[36mready\x1b[0m')
          } else if (frame.type === 'error' || frame.type === 'exit') {
            term.current?.writeln(`\r\n\x1b[31m${frame.message || frame.type}\x1b[0m`)
            setConnected(false)
          }
        } catch {
          /* ignore */
        }
      }
      ws.onclose = () => {
        setConnected(false)
        term.current?.writeln('\r\n\x1b[33mdisconnected\x1b[0m')
      }
      ws.onerror = () => setError(t('nodes.shell.wsError'))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t('nodes.shell.openFailed'))
    } finally {
      setBusy(false)
    }
  }

  function onConnectClick() {
    if (mode === 'host') {
      setHostConfirmOpen(true)
      return
    }
    void connectSession()
  }

  async function onDisconnect() {
    const sid = sessionId.current
    socket.current?.close()
    socket.current = null
    setConnected(false)
    if (sid) {
      try {
        await closeNodeShell(sid)
      } catch {
        /* ignore */
      }
    }
    sessionId.current = ''
  }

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

  const canConnect = !busy && (mode === 'host' ? hostEnabled : !!nodeId && !!workloadId)

  return (
    <div className="flex flex-col gap-3">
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
          <Button type="button" size="sm" disabled={!canConnect} onClick={onConnectClick}>
            {busy ? <Loader2Icon className="size-4 animate-spin" /> : null}
            {t('nodes.shell.connect')}
          </Button>
        ) : (
          <Button type="button" size="sm" variant="outline" onClick={() => void onDisconnect()}>
            {t('nodes.shell.disconnect')}
          </Button>
        )}
      </div>
      <div
        ref={termRef}
        className="min-h-[280px] overflow-hidden rounded-lg border bg-[#0b1220] p-2"
        data-testid={mode === 'host' ? 'node-shell-terminal' : 'workload-shell-terminal'}
      />

      <AlertDialog open={hostConfirmOpen} onOpenChange={setHostConfirmOpen}>
        <AlertDialogContent>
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
