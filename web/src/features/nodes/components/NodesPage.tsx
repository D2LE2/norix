import { useEffect, useMemo, useState, type FormEvent } from 'react'
import {
  Copy,
  Loader2Icon,
  Plus,
  Server,
  TriangleAlert,
} from 'lucide-react'
import { toast } from 'sonner'
import { cn } from 'cn'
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
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatWhen, relativeAge, shortId } from '../../../shared/lib/format'
import { statusBadgeVariant } from '../../../shared/ui/status-badge'
import type { Node } from '../../../gen/v1/agent_pb'
import { fetchControlPlaneStatus } from '../../../shared/lib/status'
import {
  cordonNode,
  createJoinToken,
  drainNode,
  listNodes,
  revokeNodeToken,
  rotateNodeToken,
  setNodeClientCert,
  updateNodeAgent,
  updateNodeSchedule,
} from '../services/nodes-api'
import { useLocale } from '../../../shared/i18n'

function nodeStatusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  return statusBadgeVariant(status === 'online' ? 'online' : 'offline')
}

function scheduleBadge(node: Node): { label: string; variant: 'default' | 'secondary' | 'destructive' | 'outline' } {
  if (node.cordoned) return { label: 'cordoned', variant: 'destructive' }
  if (node.draining) return { label: 'draining', variant: 'secondary' }
  return { label: 'ok', variant: 'default' }
}

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

export function NodesPage() {
  const { t, apiError } = useLocale()
  const [nodes, setNodes] = useState<Node[]>([])
  const [selectedId, setSelectedId] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [creating, setCreating] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [joinToken, setJoinToken] = useState<{ token: string; expiresAt: string } | null>(null)
  const [actionBusy, setActionBusy] = useState('')
  const [scheduleRole, setScheduleRole] = useState('worker')
  const [scheduleZone, setScheduleZone] = useState('default')
  const [controlPlaneUrl, setControlPlaneUrl] = useState(() => window.location.origin)
  const [controlPlaneVersion, setControlPlaneVersion] = useState('')
  const [clientCertSha, setClientCertSha] = useState('')
  const [notice, setNotice] = useState('')
  const [drainConfirmOpen, setDrainConfirmOpen] = useState(false)
  const [rotateConfirmOpen, setRotateConfirmOpen] = useState(false)
  const [revokeConfirmOpen, setRevokeConfirmOpen] = useState(false)
  const agentRelease = controlPlaneVersion
    ? (controlPlaneVersion.startsWith('v') ? controlPlaneVersion : `v${controlPlaneVersion}`)
    : 'v1.0.0-beta.5'

  const selected = nodes.find((node) => node.id === selectedId) ?? null

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
      setLoading(true)
      try {
        const [items, statusRes] = await Promise.all([
          listNodes(),
          fetchControlPlaneStatus(),
        ])
        if (!cancelled) {
          setNodes(items)
          const pub = typeof statusRes?.public_url === 'string' ? statusRes.public_url.trim() : ''
          if (pub) setControlPlaneUrl(pub.replace(/\/$/, ''))
          const ver = typeof statusRes?.version === 'string' ? statusRes.version.trim() : ''
          if (ver) setControlPlaneVersion(ver)
        }
      } catch (cause) {
        if (!cancelled) setError(cause instanceof Error ? apiError(cause.message) : t('nodes.loadFailed'))
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    const timer = window.setInterval(() => {
      void listNodes()
        .then((items) => {
          if (cancelled) return
          setNodes(items)
        })
        .catch(() => { /* keep */ })
    }, 3000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- poll interval must not reset on locale change
  }, [])

  function selectNode(id: string) {
    setSelectedId(id)
    const node = nodes.find((item) => item.id === id)
    if (node) {
      setScheduleRole(node.role || 'worker')
      setScheduleZone(node.zone || 'default')
    }
  }

  async function onCreateToken(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setCreating(true)
    setError('')
    const form = new FormData(event.currentTarget)
    try {
      const created = await createJoinToken({
        nodeName: String(form.get('name') ?? ''),
      })
      setJoinToken(created)
      setModalOpen(false)
      const items = await listNodes()
      setNodes(items)
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('nodes.joinFailed'))
    } finally {
      setCreating(false)
    }
  }

  async function copyText(_kind: 'token' | 'cmd', value: string) {
    await navigator.clipboard.writeText(value)
    toast.success(t('common.copied'))
  }

  async function refreshNodes(preferId?: string) {
    const items = await listNodes()
    setNodes(items)
    const id = preferId ?? selectedId
    if (id && !items.some((item) => item.id === id)) setSelectedId('')
    const next = id ? items.find((item) => item.id === id) : null
    if (next) {
      setScheduleRole(next.role || 'worker')
      setScheduleZone(next.zone || 'default')
    }
  }

  async function onCordon(cordoned: boolean) {
    if (!selected) return
    setActionBusy(cordoned ? 'cordon' : 'uncordon')
    setError('')
    try {
      await cordonNode(selected.id, cordoned)
      await refreshNodes(selected.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not update cordon')
    } finally {
      setActionBusy('')
    }
  }

  async function onDrain(draining: boolean) {
    if (!selected) return
    setActionBusy(draining ? 'drain' : 'undrain')
    setError('')
    try {
      const result = await drainNode(selected.id, draining)
      if (result.warnings.length > 0) {
        setError(result.warnings.join(' · '))
      }
      await refreshNodes(selected.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not update drain')
    } finally {
      setActionBusy('')
    }
  }

  async function onConfirmDrain() {
    setDrainConfirmOpen(false)
    await onDrain(true)
  }

  async function onSaveSchedule(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!selected) return
    setActionBusy('schedule')
    setError('')
    try {
      await updateNodeSchedule({
        nodeId: selected.id,
        role: scheduleRole,
        zone: scheduleZone,
        labels: selected.labels ?? {},
      })
      await refreshNodes(selected.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not save schedule')
    } finally {
      setActionBusy('')
    }
  }

  async function onUpdateAgent() {
    if (!selected || selected.isLocal) return
    setActionBusy('update-agent')
    setError('')
    try {
      await updateNodeAgent({
        nodeId: selected.id,
        version: controlPlaneVersion || undefined,
      })
      await refreshNodes(selected.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not request agent update')
    } finally {
      setActionBusy('')
    }
  }

  async function onRotateToken() {
    if (!selected || selected.isLocal) return
    setActionBusy('rotate')
    setError('')
    setNotice('')
    try {
      const result = await rotateNodeToken(selected.id)
      setNotice(result.message)
      await refreshNodes(selected.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not rotate token')
    } finally {
      setActionBusy('')
    }
  }

  async function onRevokeToken() {
    if (!selected || selected.isLocal) return
    setActionBusy('revoke')
    setError('')
    setNotice('')
    try {
      await revokeNodeToken(selected.id)
      setNotice('Node token revoked.')
      await refreshNodes(selected.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not revoke token')
    } finally {
      setActionBusy('')
    }
  }

  async function onSaveClientCert(event: FormEvent) {
    event.preventDefault()
    if (!selected || selected.isLocal) return
    setActionBusy('client-cert')
    setError('')
    setNotice('')
    try {
      await setNodeClientCert(selected.id, clientCertSha.trim())
      setNotice(clientCertSha.trim() ? 'Client cert fingerprint saved.' : 'Client cert binding cleared.')
      await refreshNodes(selected.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not save client cert')
    } finally {
      setActionBusy('')
    }
  }

  const online = nodes.filter((node) => node.status === 'online').length
  const installCommand = joinToken
    ? `curl -fsSL https://raw.githubusercontent.com/xiron902224/norix/${agentRelease}/scripts/install-agent.sh \\\n  | bash -s -- --version ${agentRelease} \\\n      --control-plane '${controlPlaneUrl}' \\\n      --token '${joinToken.token}'`
    : ''

  const tableRows = useMemo(() => nodes, [nodes])

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">{t('nodes.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('nodes.subtitle')}</p>
        </div>
        <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
          <Plus data-icon="inline-start" />
          {t('nodes.createJoin')}
        </Button>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      {online === 0 ? (
        <Alert variant="destructive">
          <TriangleAlert />
          <AlertTitle>{t('nodes.fleetOffline')}</AlertTitle>
          <AlertDescription>
            {nodes.length === 0
              ? t('nodes.emptyHint')
              : t('nodes.agentsOffline')}
          </AlertDescription>
        </Alert>
      ) : null}

      {joinToken ? (
        <Card>
          <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
            <div className="flex flex-col gap-1">
              <CardTitle className="text-base">{t('nodes.joinToken')}</CardTitle>
              <CardDescription>
                {t('nodes.expires', { when: formatWhen(joinToken.expiresAt) })}
              </CardDescription>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button type="button" size="sm" variant="outline" onClick={() => void copyText('token', joinToken.token)}>
                <Copy data-icon="inline-start" />
                {t('nodes.copyToken')}
              </Button>
              <Button type="button" size="sm" variant="outline" onClick={() => void copyText('cmd', installCommand)}>
                <Copy data-icon="inline-start" />
                {t('nodes.copyInstall')}
              </Button>
            </div>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <p className="text-sm text-muted-foreground">{t('nodes.installHelp')}</p>
            <code className="block break-all rounded-lg border bg-muted/40 p-3 font-mono text-xs">{joinToken.token}</code>
            <pre className="max-h-48 overflow-auto rounded-lg border bg-muted/40 p-3 font-mono text-xs whitespace-pre-wrap">{installCommand}</pre>
          </CardContent>
        </Card>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {[
          { label: t('nodes.metric.enrolled'), value: loading ? null : String(nodes.length) },
          { label: t('nodes.metric.online'), value: loading ? null : String(online) },
          { label: t('nodes.metric.offline'), value: loading ? null : String(nodes.length - online) },
          { label: t('nodes.metric.runtime'), value: 'docker' },
        ].map((item) => (
          <Card key={item.label} size="sm">
            <CardHeader className="pb-2">
              <CardDescription>{item.label}</CardDescription>
              <CardTitle className="text-2xl tabular-nums">
                {item.value === null ? <Skeleton className="h-7 w-10" /> : item.value}
              </CardTitle>
            </CardHeader>
          </Card>
        ))}
      </div>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(280px,380px)]">
        <Card>
          <CardHeader className="flex flex-col gap-1 sm:flex-row sm:items-center sm:justify-between">
            <div>
              <CardTitle>{t('nodes.title')}</CardTitle>
              <CardDescription>
                {loading
                  ? t('common.ellipsis')
                  : nodes.length === 1
                    ? t('common.oneResult', { count: nodes.length })
                    : t('common.manyResults', { count: nodes.length })}
                {' · '}
                <span className="text-muted-foreground">{t('nodes.pollEvery')}</span>
              </CardDescription>
            </div>
          </CardHeader>
          <CardContent>
            {loading ? (
              <div className="flex flex-col gap-2">
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-3/4" />
              </div>
            ) : nodes.length === 0 ? (
              <Empty className="border border-dashed py-10">
                <EmptyHeader>
                  <EmptyMedia variant="icon"><Server /></EmptyMedia>
                  <EmptyTitle>{t('nodes.empty')}</EmptyTitle>
                  <EmptyDescription>{t('nodes.emptyHint')}</EmptyDescription>
                </EmptyHeader>
                <EmptyContent>
                  <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                    <Plus data-icon="inline-start" />
                    {t('nodes.createJoin')}
                  </Button>
                </EmptyContent>
              </Empty>
            ) : (
              <div className="overflow-x-auto rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('nodes.table.name')}</TableHead>
                      <TableHead>{t('nodes.table.status')}</TableHead>
                      <TableHead>{t('nodes.table.roleZone')}</TableHead>
                      <TableHead>{t('nodes.table.seen')}</TableHead>
                      <TableHead>{t('nodes.table.schedule')}</TableHead>
                      <TableHead className="text-right">{t('nodes.table.workloads')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {tableRows.map((node) => {
                      const status = node.status || 'offline'
                      const sched = scheduleBadge(node)
                      const workloadCount = node.reportedWorkloadIds?.length ?? 0
                      return (
                        <TableRow
                          key={node.id}
                          className={cn(
                            'cursor-pointer',
                            selectedId === node.id && 'bg-muted',
                          )}
                          onClick={() => selectNode(node.id)}
                          data-selected={selectedId === node.id || undefined}
                        >
                          <TableCell>
                            <div className="flex flex-col gap-0.5">
                              <span className="font-medium">{node.name}</span>
                              <span className="font-mono text-xs text-muted-foreground">
                                {node.isLocal ? 'local · VPS' : (node.capabilities?.hostname || shortId(node.id, 12))}
                              </span>
                            </div>
                          </TableCell>
                          <TableCell>
                            <Badge variant={nodeStatusVariant(status)}>{status}</Badge>
                          </TableCell>
                          <TableCell className="text-muted-foreground">
                            {node.role || 'worker'} · {node.zone || 'default'}
                          </TableCell>
                          <TableCell className="text-muted-foreground">{relativeAge(node.lastSeenAt)}</TableCell>
                          <TableCell>
                            <Badge variant={sched.variant}>{sched.label}</Badge>
                          </TableCell>
                          <TableCell className="text-right tabular-nums">{workloadCount}</TableCell>
                        </TableRow>
                      )
                    })}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t('common.detail')}</CardTitle>
            <CardDescription>
              {selected ? selected.name : t('nodes.selectNodeHint')}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {!selected ? (
              <p className="text-sm text-muted-foreground">{t('nodes.selectRowHint')}</p>
            ) : (
              <>
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant={nodeStatusVariant(selected.status || 'offline')}>
                    {selected.status || 'offline'}
                  </Badge>
                  <span className="text-sm text-muted-foreground">
                    {selected.isLocal ? t('nodes.localHost') : t('nodes.remoteAgent')}
                  </span>
                </div>

                {selected.capabilities && !selected.capabilities.dockerSocket ? (
                  <Alert>
                    <TriangleAlert />
                    <AlertTitle>Docker socket</AlertTitle>
                    <AlertDescription>
                      This node has no Docker socket. Container workloads cannot run here until the agent can reach the Docker API.
                    </AlertDescription>
                  </Alert>
                ) : null}

                <dl className="grid grid-cols-1 gap-2 text-sm sm:grid-cols-2">
                  <NodeDetailFields selected={selected} controlPlaneVersion={controlPlaneVersion} />
                </dl>

                {notice ? (
                  <Alert>
                    <AlertDescription>{notice}</AlertDescription>
                  </Alert>
                ) : null}

                <div className="flex flex-wrap gap-2">
                  <Button type="button" size="sm" variant="outline" disabled={!!actionBusy || selected.cordoned} onClick={() => void onCordon(true)}>
                    {actionBusy === 'cordon' ? <Loader2Icon className="size-4 animate-spin" /> : null}
                    Cordon
                  </Button>
                  <Button type="button" size="sm" variant="outline" disabled={!!actionBusy || !selected.cordoned} onClick={() => void onCordon(false)}>
                    Uncordon
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={!!actionBusy || selected.draining}
                    onClick={() => setDrainConfirmOpen(true)}
                  >
                    Drain
                  </Button>
                  <Button type="button" size="sm" variant="outline" disabled={!!actionBusy || !selected.draining} onClick={() => void onDrain(false)}>
                    Stop drain
                  </Button>
                  {!selected.isLocal ? (
                    <>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={!!actionBusy || selected.status !== 'online'}
                        onClick={() => void onUpdateAgent()}
                        title={controlPlaneVersion ? `Pin agent to ${controlPlaneVersion}` : 'Pin agent to control-plane version'}
                      >
                        {actionBusy === 'update-agent' ? <Loader2Icon className="size-4 animate-spin" /> : null}
                        Update agent
                      </Button>
                      <Button type="button" size="sm" variant="outline" disabled={!!actionBusy} onClick={() => setRotateConfirmOpen(true)}>
                        Rotate token
                      </Button>
                      <Button type="button" size="sm" variant="destructive" disabled={!!actionBusy} onClick={() => setRevokeConfirmOpen(true)}>
                        Revoke token
                      </Button>
                    </>
                  ) : null}
                </div>

                {!selected.isLocal ? (
                  <form className="flex flex-col gap-3 border-t pt-4" onSubmit={(event) => void onSaveClientCert(event)}>
                    <FieldGroup>
                      <Field>
                        <FieldLabel htmlFor="node-client-cert">Client cert SHA-256 (optional mTLS)</FieldLabel>
                        <Input
                          id="node-client-cert"
                          value={clientCertSha}
                          onChange={(event) => setClientCertSha(event.target.value)}
                          placeholder="64 hex chars — empty clears"
                          disabled={!!actionBusy}
                        />
                      </Field>
                    </FieldGroup>
                    <Button type="submit" size="sm" variant="outline" disabled={!!actionBusy}>
                      {actionBusy === 'client-cert' ? 'Saving…' : 'Save client cert'}
                    </Button>
                  </form>
                ) : null}

                <form className="flex flex-col gap-3 border-t pt-4" onSubmit={(event) => void onSaveSchedule(event)}>
                  <FieldGroup>
                    <Field>
                      <FieldLabel htmlFor="node-schedule-role">Role</FieldLabel>
                      <select
                        id="node-schedule-role"
                        className={selectClass}
                        value={scheduleRole}
                        onChange={(event) => setScheduleRole(event.target.value)}
                        disabled={!!actionBusy}
                      >
                        <option value="worker">worker</option>
                        <option value="edge">edge</option>
                      </select>
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="node-zone">Zone</FieldLabel>
                      <Input
                        id="node-zone"
                        value={scheduleZone}
                        onChange={(event) => setScheduleZone(event.target.value)}
                        disabled={!!actionBusy}
                      />
                    </Field>
                  </FieldGroup>
                  <Button type="submit" size="sm" disabled={!!actionBusy}>
                    {actionBusy === 'schedule' ? 'Saving…' : 'Save schedule'}
                  </Button>
                </form>
              </>
            )}
          </CardContent>
        </Card>
      </div>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreateToken(event)}>
            <DialogHeader>
              <DialogTitle>{t('nodes.createJoin')}</DialogTitle>
              <DialogDescription>{t('nodes.joinHelp')}</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="node-name">Suggested name</FieldLabel>
                <Input id="node-name" name="name" placeholder="edge-1" disabled={creating} autoFocus />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={creating}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={creating}>
                {creating ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {t('nodes.createToken')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog open={drainConfirmOpen} onOpenChange={setDrainConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Start drain</AlertDialogTitle>
            <AlertDialogDescription>
              {selected
                ? `Drain workloads from “${selected.name}”? New placements skip this node until you stop drain or uncordon.`
                : 'Drain workloads from this node?'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void onConfirmDrain()}>Start drain</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={rotateConfirmOpen} onOpenChange={setRotateConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Rotate token</AlertDialogTitle>
            <AlertDialogDescription>
              {selected
                ? `Rotate credentials for “${selected.name}”? Next heartbeat delivers a new token to the agent.`
                : 'Rotate credentials for this node?'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setRotateConfirmOpen(false)
                void onRotateToken()
              }}
            >
              Rotate token
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={revokeConfirmOpen} onOpenChange={setRevokeConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Revoke token</AlertDialogTitle>
            <AlertDialogDescription>
              {selected
                ? `Revoke credentials for “${selected.name}”? Agent stops until you re-enroll with a new join token.`
                : 'Revoke credentials for this node?'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() => {
                setRevokeConfirmOpen(false)
                void onRevokeToken()
              }}
            >
              Revoke token
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}

function NodeDetailFields({
  selected,
  controlPlaneVersion,
}: {
  selected: Node
  controlPlaneVersion: string
}) {
  return (
    <>
      <div>
        <dt className="text-muted-foreground">ID</dt>
        <dd className="font-mono text-xs">{shortId(selected.id, 16)}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Role / zone</dt>
        <dd>{selected.role || 'worker'} · {selected.zone || 'default'}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Schedule</dt>
        <dd>
          {selected.cordoned ? 'cordoned' : 'schedulable'}
          {selected.draining ? ' · draining' : ''}
        </dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Seen</dt>
        <dd>{relativeAge(selected.lastSeenAt)}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Agent version</dt>
        <dd className="font-mono text-xs">{selected.capabilities?.agentVersion || '—'}</dd>
      </div>
      {selected.desiredAgentVersion ? (
        <div>
          <dt className="text-muted-foreground">Desired agent</dt>
          <dd className="font-mono text-xs">{selected.desiredAgentVersion}</dd>
        </div>
      ) : null}
      {selected.isLocal && controlPlaneVersion ? (
        <div>
          <dt className="text-muted-foreground">Control plane</dt>
          <dd className="font-mono text-xs">{controlPlaneVersion}</dd>
        </div>
      ) : null}
      <div>
        <dt className="text-muted-foreground">Hostname</dt>
        <dd>{selected.capabilities?.hostname || '—'}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">CPU / RAM</dt>
        <dd>{selected.capabilities?.cpuCores ?? 0}c · {String(selected.capabilities?.memoryTotalMb ?? 0)} MB</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">CPU uso</dt>
        <dd>{Number(selected.cpuUsagePercent || 0).toFixed(1)}%</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">RAM libre</dt>
        <dd>{String(selected.memoryFreeMb || 0)} MB</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Docker</dt>
        <dd>{selected.capabilities?.dockerSocket ? 'yes' : 'no'}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">KVM</dt>
        <dd>{selected.capabilities?.kvmLevel ?? 0}</dd>
      </div>
      {!selected.isLocal ? (
        <>
          <div>
            <dt className="text-muted-foreground">Token rotate</dt>
            <dd>{selected.credentialRotatePending ? 'pending (next heartbeat)' : 'idle'}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">mTLS cert</dt>
            <dd>{selected.clientCertConfigured ? 'bound' : 'not set'}</dd>
          </div>
        </>
      ) : null}
    </>
  )
}