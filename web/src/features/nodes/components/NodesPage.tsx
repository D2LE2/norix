import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { Copy, Loader2Icon, Plus, Server, TriangleAlert } from 'lucide-react'
import { toast } from 'sonner'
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
import type { Node } from '../../../gen/v1/agent_pb'
import { fetchControlPlaneStatus } from '../../../shared/lib/status'
import { createJoinToken, listNodes } from '../services/nodes-api'
import { useLocale } from '../../../shared/i18n'
import { nodeStatusVariant, scheduleBadge } from '../lib/node-display'

export function NodesPage() {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [nodes, setNodes] = useState<Node[]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [creating, setCreating] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [joinToken, setJoinToken] = useState<{ token: string; expiresAt: string } | null>(null)
  const [controlPlaneUrl, setControlPlaneUrl] = useState(() => window.location.origin)
  const [controlPlaneVersion, setControlPlaneVersion] = useState('')
  const agentRelease = controlPlaneVersion
    ? controlPlaneVersion.startsWith('v') ? controlPlaneVersion : `v${controlPlaneVersion}`
    : 'v1.0.0-beta.5'

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
      setLoading(true)
      try {
        const [items, statusRes] = await Promise.all([listNodes(), fetchControlPlaneStatus()])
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
            {nodes.length === 0 ? t('nodes.emptyHint') : t('nodes.agentsOffline')}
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
            <pre className="max-h-48 overflow-auto rounded-lg border bg-muted/40 p-3 font-mono text-xs whitespace-pre-wrap">
              {installCommand}
            </pre>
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
                <EmptyMedia variant="icon">
                  <Server />
                </EmptyMedia>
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
            <>
              <p className="mb-3 text-sm text-muted-foreground">{t('common.openResourceHint')}</p>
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
                          className="cursor-pointer"
                          onClick={() => navigate(`/nodes/${node.id}`)}
                        >
                          <TableCell>
                            <div className="flex flex-col gap-0.5">
                              <span className="font-medium">{node.name}</span>
                              <span className="font-mono text-xs text-muted-foreground">
                                {node.isLocal ? 'local · VPS' : node.capabilities?.hostname || shortId(node.id, 12)}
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
            </>
          )}
        </CardContent>
      </Card>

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
    </section>
  )
}