import { useEffect, useState, type FormEvent } from 'react'
import { Layers } from 'lucide-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { statusBadgeVariant, statusLabel } from '../../../shared/ui/status-badge'
import { shortId } from '../../../shared/lib/format'
import type { ComposeStack, ComposeStackLogLine, ComposeStackService } from '../../../gen/v1/workload_pb'
import {
  composeStackAction,
  getComposeStack,
  listComposeStacks,
  updateComposeStack,
  type ComposeStackAction,
  type ComposeStackSettings,
} from '../services/projects-api'
import {
  domainsToLines,
  parseDomainLines,
  parseServiceList,
  parseVariableLines,
} from '../services/compose-stack-form'

function serviceStatus(svc: ComposeStackService): string {
  if (svc.state === 'exited') return svc.exitCode === 0 ? 'stopped' : 'failed'
  if (svc.state === 'running' && svc.health === 'unhealthy') return 'degraded'
  if (svc.state === 'running' && svc.health === 'starting') return 'deploying'
  if (svc.state === 'running') return 'running'
  if (svc.state === 'restarting' || svc.state === 'dead') return 'failed'
  return 'pending'
}

function serviceLabel(svc: ComposeStackService): string {
  if (svc.state === 'exited') return svc.exitCode === 0 ? 'Completed' : `Exited ${svc.exitCode}`
  if (svc.health) return `${svc.state} · ${svc.health}`
  return svc.state || 'unknown'
}

function stackHint(stack: ComposeStack): string {
  if (stack.message) return stack.message
  if (!stack.assignedNodeId) return 'Waiting for an agent with Docker to claim this stack.'
  if (stack.status === 'pending') return 'Queued. The agent applies it on its next heartbeat.'
  if (stack.status === 'removing') return 'Running docker compose down. Volumes are kept unless you choose to purge them.'
  return ''
}

function StackLogs({ stack }: { stack: ComposeStack }) {
  const [service, setService] = useState('')
  const [lines, setLines] = useState<ComposeStackLogLine[]>([])
  const [loaded, setLoaded] = useState(false)

  useEffect(() => {
    let cancelled = false
    const load = () => {
      void getComposeStack(stack.id, service, 300)
        .then((result) => {
          if (cancelled) return
          setLines(result.logs)
          setLoaded(true)
        })
        .catch(() => {
          /* keep last lines */
        })
    }
    load()
    const timer = window.setInterval(load, 4000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [stack.id, service])

  const names = ['_deploy', ...stack.services.map((svc) => svc.name)]
  return (
    <div className="mt-3 space-y-2">
      <div className="space-y-1.5">
        <Label htmlFor={`stack-logs-${stack.id}`}>Service</Label>
        <select
          id={`stack-logs-${stack.id}`}
          className="flex h-8 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50"
          value={service}
          onChange={(event) => setService(event.target.value)}
        >
          <option value="">All services</option>
          {names.map((name) => (
            <option key={name} value={name}>
              {name === '_deploy' ? 'deploy output' : name}
            </option>
          ))}
        </select>
      </div>
      <pre className="max-h-64 overflow-auto rounded-lg border bg-muted/40 p-3 font-mono text-xs leading-relaxed">
        {lines.length
          ? lines
              .slice(-200)
              .map((line) => (service ? line.line : `${line.service.padEnd(14)} | ${line.line}`))
              .join('\n')
          : loaded
            ? 'No log lines yet.'
            : 'Loading logs…'}
      </pre>
    </div>
  )
}

function StackSettings({ stack }: { stack: ComposeStack }) {
  const domains = Object.entries(stack.domains)
  return (
    <dl className="mt-3 grid gap-2 text-sm sm:grid-cols-2">
      <div>
        <dt className="text-muted-foreground">Public services</dt>
        <dd className="font-mono text-xs">
          {stack.publicServices.length ? stack.publicServices.join(', ') : 'none (all internal)'}
        </dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Domains</dt>
        <dd className="font-mono text-xs">
          {domains.length ? domains.map(([svc, host]) => `${host} → ${svc}`).join(' · ') : 'none'}
        </dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Variables</dt>
        <dd className="font-mono text-xs">
          {stack.variableNames.length ? stack.variableNames.join(', ') : 'none'}
        </dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Volumes</dt>
        <dd className="font-mono text-xs">
          {stack.volumes.length
            ? stack.volumes
                .map((volume) => `${volume.name} (${volume.kind}${volume.source ? `: ${volume.source}` : ''})`)
                .join(' · ')
            : 'none'}
        </dd>
      </div>
    </dl>
  )
}

function StackConfigForm({ stack, onSaved }: { stack: ComposeStack; onSaved: (stack: ComposeStack) => void }) {
  const [publicText, setPublicText] = useState(stack.publicServices.join(', '))
  const [domainText, setDomainText] = useState(domainsToLines(stack.domains))
  const [variableText, setVariableText] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    let settings: ComposeStackSettings
    try {
      settings = {
        publicServices: parseServiceList(publicText),
        domains: parseDomainLines(domainText),
        variables: parseVariableLines(variableText, false),
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Invalid configuration')
      return
    }
    setSaving(true)
    try {
      const updated = await updateComposeStack({ id: stack.id, ...settings })
      setVariableText('')
      if (updated) onSaved(updated)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not save configuration')
    } finally {
      setSaving(false)
    }
  }

  return (
    <form className="mt-3 space-y-3 rounded-lg border p-3" onSubmit={(event) => void onSubmit(event)}>
      <div className="space-y-1.5">
        <Label htmlFor={`stack-public-${stack.id}`}>Public services (comma-separated)</Label>
        <Input
          id={`stack-public-${stack.id}`}
          value={publicText}
          onChange={(event) => setPublicText(event.target.value)}
          placeholder="web"
        />
      </div>
      <div className="space-y-1.5">
        <Label htmlFor={`stack-domains-${stack.id}`}>Domains (service=hostname per line)</Label>
        <Textarea
          id={`stack-domains-${stack.id}`}
          rows={3}
          value={domainText}
          onChange={(event) => setDomainText(event.target.value)}
          placeholder="web=app.example.com"
        />
      </div>
      <div className="space-y-1.5">
        <Label htmlFor={`stack-vars-${stack.id}`}>Set variables (NAME=value; NAME= removes)</Label>
        <Textarea
          id={`stack-vars-${stack.id}`}
          rows={3}
          value={variableText}
          onChange={(event) => setVariableText(event.target.value)}
          placeholder="DATABASE_PASSWORD=change-me"
        />
      </div>
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      <Button type="submit" disabled={saving}>
        {saving ? 'Saving…' : 'Save configuration'}
      </Button>
    </form>
  )
}

export function ComposeStacksPanel({ projectId, refreshKey }: { projectId: string; refreshKey: number }) {
  const [stacks, setStacks] = useState<ComposeStack[]>([])
  const [openLogs, setOpenLogs] = useState<string>('')
  const [openConfig, setOpenConfig] = useState<string>('')
  const [purgeOnDelete, setPurgeOnDelete] = useState<Record<string, boolean>>({})
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    let cancelled = false
    const load = () => {
      void listComposeStacks(projectId)
        .then((items) => {
          if (!cancelled) setStacks(items)
        })
        .catch(() => {
          /* keep */
        })
    }
    load()
    const timer = window.setInterval(load, 4000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [projectId, refreshKey])

  function replaceStack(updated: ComposeStack) {
    setStacks((current) => current.map((item) => (item.id === updated.id ? updated : item)))
  }

  async function onAction(stack: ComposeStack, action: ComposeStackAction) {
    const purge = action === 'delete' && !!purgeOnDelete[stack.id]
    if (action === 'delete') {
      const message = purge
        ? `Delete stack “${stack.name}” and PURGE its named volumes and checkout? Data cannot be recovered.`
        : `Delete stack “${stack.name}”? Containers are removed; named volumes are kept.`
      if (!window.confirm(message)) return
    }
    setBusy(`${stack.id}:${action}`)
    setError('')
    try {
      const updated = await composeStackAction(stack.id, action, purge)
      setStacks((current) =>
        updated?.status === 'removed'
          ? current.filter((item) => item.id !== stack.id)
          : current.map((item) => (item.id === stack.id && updated ? updated : item)),
      )
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : `Could not ${action} stack`)
    } finally {
      setBusy('')
    }
  }

  if (stacks.length === 0) return null

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <strong className="inline-flex items-center gap-1.5 text-sm">
          <Layers className="size-3.5" /> {stacks.length} compose stack{stacks.length === 1 ? '' : 's'}
        </strong>
        <span className="text-sm text-muted-foreground">Applied as a unit with docker compose on one agent</span>
      </div>
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {stacks.map((stack) => {
        const hint = stackHint(stack)
        const stopped = stack.desiredAction === 'stop'
        return (
          <Card key={stack.id}>
            <CardHeader className="flex flex-row flex-wrap items-start justify-between gap-2 space-y-0 pb-2">
              <div className="min-w-0 space-y-1">
                <CardTitle className="text-base">{stack.name}</CardTitle>
                <p className="truncate font-mono text-xs text-muted-foreground">
                  {shortId(stack.gitUrl, 48)} @ {stack.gitRef} · {stack.composePath}
                </p>
              </div>
              <Badge variant={statusBadgeVariant(stack.status)}>{statusLabel(stack.status)}</Badge>
            </CardHeader>
            <CardContent className="space-y-3">
              {hint ? (
                <p className={stack.status === 'failed' ? 'text-sm text-destructive' : 'text-sm text-muted-foreground'}>
                  {hint}
                </p>
              ) : null}
              {stack.services.length ? (
                <ul className="flex flex-wrap gap-2">
                  {stack.services.map((svc) => (
                    <li key={svc.name} className="inline-flex items-center gap-1.5 text-sm">
                      <Badge variant={statusBadgeVariant(serviceStatus(svc))}>{svc.name}</Badge>
                      <span className="text-muted-foreground">{serviceLabel(svc)}</span>
                      {svc.ports ? <span className="font-mono text-xs text-muted-foreground">· {svc.ports}</span> : null}
                    </li>
                  ))}
                </ul>
              ) : null}
              <StackSettings stack={stack} />
              <div className="flex flex-wrap items-center gap-2">
                {stopped ? (
                  <Button type="button" variant="secondary" size="sm" disabled={!!busy} onClick={() => void onAction(stack, 'start')}>
                    Start
                  </Button>
                ) : (
                  <Button type="button" variant="secondary" size="sm" disabled={!!busy} onClick={() => void onAction(stack, 'stop')}>
                    Stop
                  </Button>
                )}
                <Button type="button" variant="secondary" size="sm" disabled={!!busy} onClick={() => void onAction(stack, 'redeploy')}>
                  Redeploy
                </Button>
                <Button type="button" variant="secondary" size="sm" onClick={() => setOpenLogs(openLogs === stack.id ? '' : stack.id)}>
                  {openLogs === stack.id ? 'Hide logs' : 'Logs'}
                </Button>
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => setOpenConfig(openConfig === stack.id ? '' : stack.id)}
                >
                  {openConfig === stack.id ? 'Close settings' : 'Settings'}
                </Button>
                <label className="inline-flex items-center gap-1.5 text-sm text-muted-foreground">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-primary"
                    checked={!!purgeOnDelete[stack.id]}
                    onChange={(event) =>
                      setPurgeOnDelete((current) => ({ ...current, [stack.id]: event.target.checked }))
                    }
                  />
                  Purge volumes on delete
                </label>
                <Button type="button" variant="destructive" size="sm" disabled={!!busy} onClick={() => void onAction(stack, 'delete')}>
                  Delete
                </Button>
                <span className="font-mono text-xs text-muted-foreground">
                  {stack.composeProject} · gen {String(stack.observedGeneration)}/{String(stack.desiredGeneration)}
                </span>
              </div>
              {openConfig === stack.id ? <StackConfigForm stack={stack} onSaved={replaceStack} /> : null}
              {openLogs === stack.id ? <StackLogs stack={stack} /> : null}
            </CardContent>
          </Card>
        )
      })}
    </section>
  )
}
