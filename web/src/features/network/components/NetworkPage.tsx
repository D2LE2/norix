import { useEffect, useState, type FormEvent } from 'react'
import { Loader2Icon, Network, Plus, TriangleAlert } from 'lucide-react'
import { cn } from 'cn'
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
import type { EgressPolicy, GetNetworkStatusResponse, NodeNetworkStatus } from '../../../gen/v1/agent_pb'
import type { Project, Workload } from '../../../gen/v1/workload_pb'
import { listProjects, listWorkloads } from '../../projects/services/projects-api'
import { getNetworkStatus, listEgressPolicies, upsertEgressPolicy } from '../services/network-api'

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

function statusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = (status || '').toLowerCase()
  if (key === 'ready' || key === 'online' || key === 'allow') return 'default'
  if (key === 'pending' || key === 'degraded') return 'secondary'
  if (key === 'failed' || key === 'deny') return 'destructive'
  return 'outline'
}

export function NetworkPage() {
  const [status, setStatus] = useState<GetNetworkStatusResponse | null>(null)
  const [policies, setPolicies] = useState<EgressPolicy[]>([])
  const [projects, setProjects] = useState<Project[]>([])
  const [workloads, setWorkloads] = useState<Workload[]>([])
  const [projectId, setProjectId] = useState('')
  const [workloadId, setWorkloadId] = useState('')
  const [selectedId, setSelectedId] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)

  async function refresh() {
    try {
      const [networkStatus, egress, projectItems] = await Promise.all([
        getNetworkStatus(),
        listEgressPolicies(),
        listProjects(),
      ])
      setStatus(networkStatus)
      setPolicies(egress)
      setProjects(projectItems)
      if (!projectId && projectItems[0]) setProjectId(projectItems[0].id)
      if (selectedId && !egress.some((policy) => (policy.id || policy.workloadId) === selectedId)
        && !networkStatus?.nodes?.some((node) => node.nodeId === selectedId)) {
        setSelectedId('')
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not load network status')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void refresh()
    const timer = window.setInterval(() => {
      void getNetworkStatus().then(setStatus).catch(() => { /* keep last */ })
    }, 5000)
    return () => window.clearInterval(timer)
  }, [])

  useEffect(() => {
    if (!projectId) {
      setWorkloads([])
      setWorkloadId('')
      return
    }
    void listWorkloads(projectId)
      .then((items) => {
        setWorkloads(items)
        setWorkloadId((current) =>
          current && items.some((item) => item.id === current) ? current : (items[0]?.id ?? ''),
        )
      })
      .catch((cause) => setError(cause instanceof Error ? cause.message : 'Could not load workloads'))
  }, [projectId])

  async function onEgress(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    setNotice('')
    const form = new FormData(event.currentTarget)
    const mode = String(form.get('mode') ?? 'allow')
    const allowRaw = String(form.get('allowlist') ?? '')
    const allowlist = allowRaw
      .split(/[\s,]+/)
      .map((item) => item.trim())
      .filter(Boolean)
    const targetWorkload = String(form.get('workloadId') ?? workloadId)
    try {
      await upsertEgressPolicy({
        workloadId: targetWorkload,
        mode,
        allowlist,
      })
      setNotice(`Egress policy: ${mode}`)
      setModalOpen(false)
      await refresh()
      setSelectedId(targetWorkload)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not update egress policy')
    } finally {
      setBusy(false)
    }
  }

  const nodes = status?.nodes ?? []
  const records = status?.records ?? []
  const pending = nodes.filter((node) => node.networkStatus === 'pending' || node.networkStatus === 'degraded').length
  const selected = policies.find((policy) => (policy.id || policy.workloadId) === selectedId) ?? null
  const selectedNode = selected
    ? null
    : nodes.find((node) => node.nodeId === selectedId) ?? null

  const metrics = [
    { label: 'Nodes ready', value: loading ? null : `${status?.nodesReady ?? 0}/${status?.nodesTotal ?? 0}` },
    { label: 'DNS', value: loading ? null : String(status?.dnsRecords ?? 0) },
    { label: 'Certificates', value: loading ? null : String(status?.certificates ?? 0) },
    { label: 'Overlay', value: status?.overlayCidr || '10.88.0.0/16' },
    { label: 'Apply', value: status?.applyEnabled ? 'active' : 'dry-run' },
    { label: 'Policies', value: loading ? null : String(policies.length) },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">Network</h1>
          <p className="text-sm text-muted-foreground">
            WireGuard overlay, internal DNS (*.norix.internal), isolation, and egress
          </p>
        </div>
        <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
          <Plus data-icon="inline-start" />
          Egress policy
        </Button>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? <p className="text-sm text-muted-foreground" role="status">{notice}</p> : null}

      {pending > 0 ? (
        <Alert>
          <TriangleAlert />
          <AlertTitle>{pending} node{pending === 1 ? '' : 's'} with pending network</AlertTitle>
          <AlertDescription>
            Localruntime writes mesh configs on each reconcile. Set NORIX_APPLY_WIREGUARD=1 to bring up wg-norix.
          </AlertDescription>
        </Alert>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
        {metrics.map((item) => (
          <Card key={item.label} size="sm">
            <CardHeader className="pb-2">
              <CardDescription>{item.label}</CardDescription>
              <CardTitle className="text-xl tabular-nums">
                {item.value === null ? <Skeleton className="h-7 w-10" /> : item.value}
              </CardTitle>
            </CardHeader>
          </Card>
        ))}
      </div>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(280px,380px)]">
        <Card>
          <CardHeader>
            <CardTitle>Egress & mesh</CardTitle>
            <CardDescription>
              {loading ? '…' : `${policies.length} polic${policies.length === 1 ? 'y' : 'ies'}`}
              {' · '}
              {records.length} DNS record{records.length === 1 ? '' : 's'} · poll 5s
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {loading ? (
              <Skeleton className="h-24 w-full" />
            ) : policies.length === 0 && nodes.length === 0 ? (
              <Empty className="border border-dashed py-10">
                <EmptyHeader>
                  <EmptyMedia variant="icon"><Network /></EmptyMedia>
                  <EmptyTitle>No network data</EmptyTitle>
                  <EmptyDescription>No egress policies. Create one for allow / deny / allowlist.</EmptyDescription>
                </EmptyHeader>
                <EmptyContent>
                  <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                    <Plus data-icon="inline-start" />
                    Egress policy
                  </Button>
                </EmptyContent>
              </Empty>
            ) : (
              <>
                <div className="overflow-x-auto rounded-lg border">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Workload</TableHead>
                        <TableHead>Mode</TableHead>
                        <TableHead>Allowlist</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {policies.length === 0 ? (
                        <TableRow>
                          <TableCell colSpan={3} className="text-muted-foreground">No egress policies.</TableCell>
                        </TableRow>
                      ) : (
                        policies.map((policy) => {
                          const id = policy.id || policy.workloadId
                          return (
                            <TableRow
                              key={id}
                              className={cn('cursor-pointer', selectedId === id && 'bg-muted')}
                              onClick={() => setSelectedId(id)}
                            >
                              <TableCell className="font-mono text-xs">{policy.workloadId}</TableCell>
                              <TableCell>
                                <Badge variant={statusVariant(policy.mode || 'allow')}>{policy.mode || 'allow'}</Badge>
                              </TableCell>
                              <TableCell className="max-w-[200px] truncate font-mono text-xs">
                                {policy.allowlist.length > 0 ? policy.allowlist.join(', ') : '—'}
                              </TableCell>
                            </TableRow>
                          )
                        })
                      )}
                    </TableBody>
                  </Table>
                </div>
                {nodes.length > 0 ? (
                  <div className="overflow-x-auto rounded-lg border">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>Mesh node</TableHead>
                          <TableHead>Status</TableHead>
                          <TableHead>WG</TableHead>
                          <TableHead>Error</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {nodes.map((node) => (
                          <TableRow
                            key={node.nodeId}
                            className={cn('cursor-pointer', selectedId === node.nodeId && 'bg-muted')}
                            onClick={() => setSelectedId(node.nodeId)}
                          >
                            <TableCell className="font-medium">{node.name}</TableCell>
                            <TableCell>
                              <Badge variant={statusVariant(node.networkStatus || 'pending')}>
                                {node.networkStatus || 'pending'}
                              </Badge>
                            </TableCell>
                            <TableCell className="font-mono text-xs">{node.wgAddress || '—'}</TableCell>
                            <TableCell>{node.lastError || '—'}</TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                ) : null}
              </>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">Detail</CardTitle>
            <CardDescription>
              {selected ? 'Egress policy' : selectedNode ? selectedNode.name : 'Select a policy or mesh node.'}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {selected ? (
              <>
                <p className="font-mono text-sm">{selected.workloadId}</p>
                <dl className="grid grid-cols-1 gap-2 text-sm">
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Mode</dt><dd>{selected.mode || 'allow'}</dd></div>
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">ID</dt><dd className="font-mono text-xs">{selected.id || '—'}</dd></div>
                  <div className="flex flex-col gap-1">
                    <dt className="text-muted-foreground">Allowlist</dt>
                    <dd className="font-mono text-xs break-all">
                      {selected.allowlist.length > 0 ? selected.allowlist.join(', ') : '—'}
                    </dd>
                  </div>
                </dl>
                <p className="text-sm text-muted-foreground">Applied in nftables when apply is active.</p>
              </>
            ) : selectedNode ? (
              <NodeDetail node={selectedNode} />
            ) : (
              <>
                <p className="text-sm text-muted-foreground">Select a policy or a mesh node.</p>
                {records.length > 0 ? (
                  <div className="flex flex-col gap-2">
                    <h4 className="text-sm font-medium">Internal DNS</h4>
                    <ul className="flex flex-col gap-2 text-sm">
                      {records.slice(0, 8).map((record) => (
                        <li key={`${record.name}-${record.type}`}>
                          <span className="font-mono font-medium">{record.name}</span>
                          <p className="text-xs text-muted-foreground">{record.type} → {record.value}</p>
                        </li>
                      ))}
                    </ul>
                    {records.length > 8 ? (
                      <p className="text-xs text-muted-foreground">+{records.length - 8} more</p>
                    ) : null}
                  </div>
                ) : (
                  <p className="text-sm text-muted-foreground">
                    Deploy a workload to publish DNS (name.project.norix.internal).
                  </p>
                )}
              </>
            )}
          </CardContent>
        </Card>
      </div>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onEgress(event)}>
            <DialogHeader>
              <DialogTitle>Egress policy</DialogTitle>
              <DialogDescription>Set allow, deny, or CIDR allowlist for a workload.</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="net-project">Project</FieldLabel>
                <select
                  id="net-project"
                  className={selectClass}
                  value={projectId}
                  onChange={(event) => setProjectId(event.target.value)}
                  required
                >
                  <option value="" disabled>Select</option>
                  {projects.map((project) => (
                    <option key={project.id} value={project.id}>{project.name}</option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="net-workload">Workload</FieldLabel>
                <select
                  id="net-workload"
                  name="workloadId"
                  className={selectClass}
                  value={workloadId}
                  onChange={(event) => setWorkloadId(event.target.value)}
                  required
                >
                  <option value="" disabled>Select</option>
                  {workloads.map((workload) => (
                    <option key={workload.id} value={workload.id}>{workload.name}</option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="net-mode">Mode</FieldLabel>
                <select id="net-mode" name="mode" className={selectClass} defaultValue="allow">
                  <option value="allow">allow</option>
                  <option value="deny">deny</option>
                  <option value="allowlist">allowlist</option>
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="net-allowlist">Allowlist CIDRs</FieldLabel>
                <Input id="net-allowlist" name="allowlist" placeholder="1.1.1.1/32 8.8.8.8/32" disabled={busy} />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={busy}>Cancel</Button>
              <Button type="submit" disabled={busy}>
                {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {busy ? 'Saving…' : 'Save policy'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  )
}

function NodeDetail({ node }: { node: NodeNetworkStatus }) {
  return (
    <>
      <h3 className="font-semibold">{node.name}</h3>
      <p className="text-sm text-muted-foreground">WireGuard mesh node</p>
      <dl className="mt-3 grid grid-cols-1 gap-2 text-sm">
        <div className="flex justify-between gap-2">
          <dt className="text-muted-foreground">Status</dt>
          <dd>{node.networkStatus || 'pending'}</dd>
        </div>
        <div className="flex justify-between gap-2">
          <dt className="text-muted-foreground">WG</dt>
          <dd className="font-mono text-xs">{node.wgAddress || '—'}</dd>
        </div>
        <div className="flex justify-between gap-2">
          <dt className="text-muted-foreground">Error</dt>
          <dd>{node.lastError || '—'}</dd>
        </div>
      </dl>
    </>
  )
}