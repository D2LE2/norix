import { useEffect, useRef, useState } from 'react'
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { Loader2Icon, TerminalSquare } from 'lucide-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { closeNodeShell, getNodeShellFeatures, openNodeShell } from '../services/nodes-api'
import { sessionStore } from '../../auth/services/session'
import { useLocale } from '../../../shared/i18n'

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

function wsBase(): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${window.location.host}`
}

export function NodeShellPanel({
  nodeId,
  reportedWorkloadIds,
}: {
  nodeId: string
  reportedWorkloadIds: string[]
}) {
  const { t } = useLocale()
  const termRef = useRef<HTMLDivElement | null>(null)
  const term = useRef<Terminal | null>(null)
  const fit = useRef<FitAddon | null>(null)
  const socket = useRef<WebSocket | null>(null)
  const sessionId = useRef('')
  const [enabled, setEnabled] = useState<boolean | null>(null)
  const [hostEnabled, setHostEnabled] = useState(false)
  const [mode, setMode] = useState<'workload' | 'host'>('workload')
  const [workloadId, setWorkloadId] = useState(reportedWorkloadIds[0] ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [connected, setConnected] = useState(false)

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
    const t = new Terminal({
      cursorBlink: true,
      fontSize: 13,
      theme: { background: '#0b1220', foreground: '#e2e8f0' },
    })
    const f = new FitAddon()
    t.loadAddon(f)
    t.open(termRef.current)
    f.fit()
    term.current = t
    fit.current = f
    const onResize = () => f.fit()
    window.addEventListener('resize', onResize)
    return () => {
      window.removeEventListener('resize', onResize)
      t.dispose()
      term.current = null
    }
  }, [])

  useEffect(() => {
    if (reportedWorkloadIds[0] && !workloadId) {
      setWorkloadId(reportedWorkloadIds[0])
    }
  }, [reportedWorkloadIds, workloadId])

  async function onConnect() {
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
              const raw = atob(frame.data)
              term.current?.write(raw)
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

  return (
    <div className="flex flex-col gap-3">
      <Alert>
        <AlertDescription>{t('nodes.shell.warning')}</AlertDescription>
      </Alert>
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end">
        <Field className="sm:w-40">
          <FieldLabel htmlFor="shell-mode">{t('nodes.shell.mode')}</FieldLabel>
          <select
            id="shell-mode"
            className={selectClass}
            value={mode}
            disabled={connected}
            onChange={(e) => setMode(e.target.value as 'workload' | 'host')}
          >
            <option value="workload">{t('nodes.shell.modeWorkload')}</option>
            <option value="host" disabled={!hostEnabled}>
              {t('nodes.shell.modeHost')}
              {!hostEnabled ? ' (off)' : ''}
            </option>
          </select>
        </Field>
        {mode === 'workload' ? (
          <Field className="flex-1">
            <FieldLabel htmlFor="shell-wl">{t('nodes.shell.workloadId')}</FieldLabel>
            <Input
              id="shell-wl"
              value={workloadId}
              disabled={connected}
              onChange={(e) => setWorkloadId(e.target.value)}
              placeholder="uuid"
              list="shell-wl-options"
            />
            <datalist id="shell-wl-options">
              {reportedWorkloadIds.map((id) => (
                <option key={id} value={id} />
              ))}
            </datalist>
          </Field>
        ) : null}
        <div className="flex gap-2">
          {!connected ? (
            <Button type="button" size="sm" disabled={busy || (mode === 'workload' && !workloadId)} onClick={() => void onConnect()}>
              {busy ? <Loader2Icon className="size-4 animate-spin" /> : null}
              {t('nodes.shell.connect')}
            </Button>
          ) : (
            <Button type="button" size="sm" variant="outline" onClick={() => void onDisconnect()}>
              {t('nodes.shell.disconnect')}
            </Button>
          )}
        </div>
      </div>
      <div
        ref={termRef}
        className="min-h-[280px] overflow-hidden rounded-lg border bg-[#0b1220] p-2"
        data-testid="node-shell-terminal"
      />
    </div>
  )
}
