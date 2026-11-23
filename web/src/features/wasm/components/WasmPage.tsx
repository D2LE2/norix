import { useEffect, useState, type FormEvent } from 'react'
import { Cpu, Loader2Icon, Plus } from 'lucide-react'
import { cn } from 'cn'
import { Alert, AlertDescription } from '@/components/ui/alert'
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
import type { WasmFunction } from '../../../gen/v1/wasm_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { listProjects } from '../../projects/services/projects-api'
import { createWasmFunction, listWasmFunctions } from '../services/wasm-api'

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

function statusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = (status || '').toLowerCase()
  if (key === 'running' || key === 'ready') return 'default'
  if (key === 'failed') return 'destructive'
  if (key === 'pending' || key === 'deploying') return 'secondary'
  return 'outline'
}

export function WasmPage() {
  const [projects, setProjects] = useState<Project[]>([])
  const [items, setItems] = useState<WasmFunction[]>([])
  const [projectId, setProjectId] = useState('')
  const [selectedId, setSelectedId] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [loading, setLoading] = useState(true)

  async function refresh(selectedProject = projectId) {
    const [projectItems, functions] = await Promise.all([
      listProjects(),
      listWasmFunctions(selectedProject),
    ])
    setProjects(projectItems)
    setItems(functions)
    if (!selectedProject && projectItems[0]) setProjectId(projectItems[0].id)
    if (selectedId && !functions.some((item) => item.id === selectedId)) setSelectedId('')
    setLoading(false)
  }

  useEffect(() => {
    void refresh().catch((cause) => {
      setError(cause instanceof Error ? cause.message : 'Could not load Wasm functions')
      setLoading(false)
    })
  }, [])

  useEffect(() => {
    if (!projectId) return
    void listWasmFunctions(projectId).then((functions) => {
      setItems(functions)
      if (selectedId && !functions.some((item) => item.id === selectedId)) setSelectedId('')
    }).catch(() => { /* keep */ })
  }, [projectId])

  const selected = items.find((item) => item.id === selectedId) ?? null
  const ready = items.filter((item) => item.status === 'running' || item.status === 'ready').length
  const pending = items.filter((item) => item.status === 'pending' || item.status === 'deploying').length
  const failed = items.filter((item) => item.status === 'failed').length

  async function onCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    setNotice('')
    const form = new FormData(event.currentTarget)
    try {
      const created = await createWasmFunction({
        projectId: String(form.get('projectId') ?? projectId),
        name: String(form.get('name') ?? ''),
        imageRef: String(form.get('imageRef') ?? ''),
        fuelLimit: BigInt(String(form.get('fuelLimit') ?? '1000000000')),
        memoryLimitMb: Number(form.get('memoryLimitMb') ?? 64),
      })
      setNotice('Wasm function created')
      setModalOpen(false)
      await refresh(projectId)
      if (created?.id) setSelectedId(created.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not create Wasm function')
    } finally {
      setBusy(false)
    }
  }

  const metrics = [
    { label: 'Functions', value: loading ? null : String(items.length) },
    { label: 'Active', value: loading ? null : String(ready) },
    { label: 'Pending', value: loading ? null : String(pending) },
    { label: 'Failed', value: loading ? null : String(failed) },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">Wasm functions</h1>
          <p className="text-sm text-muted-foreground">Wasm components with fuel/memory limits and WASI HTTP</p>
        </div>
        <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
          <Plus data-icon="inline-start" />
          New function
        </Button>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? <p className="text-sm text-muted-foreground" role="status">{notice}</p> : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {metrics.map((item) => (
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
          <CardHeader className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <CardTitle>Functions</CardTitle>
            <select
              aria-label="Project"
              className={cn(selectClass, 'sm:w-48')}
              value={projectId}
              onChange={(e) => setProjectId(e.target.value)}
            >
              <option value="" disabled>Select project</option>
              {projects.map((project) => (
                <option key={project.id} value={project.id}>{project.name}</option>
              ))}
            </select>
          </CardHeader>
          <CardContent>
            {loading ? (
              <Skeleton className="h-24 w-full" />
            ) : items.length === 0 ? (
              <Empty className="border border-dashed py-10">
                <EmptyHeader>
                  <EmptyMedia variant="icon"><Cpu /></EmptyMedia>
                  <EmptyTitle>No functions</EmptyTitle>
                  <EmptyDescription>No Wasm functions in this project.</EmptyDescription>
                </EmptyHeader>
                <EmptyContent>
                  <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                    <Plus data-icon="inline-start" />
                    New function
                  </Button>
                </EmptyContent>
              </Empty>
            ) : (
              <div className="overflow-x-auto rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Name</TableHead>
                      <TableHead>Status</TableHead>
                      <TableHead>Image</TableHead>
                      <TableHead>Fuel</TableHead>
                      <TableHead>Memory</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {items.map((item) => (
                      <TableRow
                        key={item.id}
                        className={cn('cursor-pointer', selectedId === item.id && 'bg-muted')}
                        onClick={() => setSelectedId(item.id)}
                      >
                        <TableCell>
                          <div className="flex flex-col gap-0.5">
                            <span className="font-medium">{item.name}</span>
                            <span className="font-mono text-xs text-muted-foreground">{item.id}</span>
                          </div>
                        </TableCell>
                        <TableCell>
                          <Badge variant={statusVariant(item.status || 'pending')}>{item.status || 'pending'}</Badge>
                        </TableCell>
                        <TableCell className="max-w-[140px] truncate">{item.imageRef || '—'}</TableCell>
                        <TableCell>{String(item.fuelLimit)}</TableCell>
                        <TableCell>{item.memoryLimitMb} MB</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">Detail</CardTitle>
            <CardDescription>
              {selected ? selected.name : 'Select a function to view image, fuel, and memory.'}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {!selected ? (
              <p className="text-sm text-muted-foreground">Select a row in the table.</p>
            ) : (
              <>
                <Badge variant={statusVariant(selected.status || 'pending')}>{selected.status || 'pending'}</Badge>
                <dl className="grid grid-cols-1 gap-2 text-sm">
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Image</dt><dd className="truncate">{selected.imageRef || '—'}</dd></div>
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Fuel</dt><dd>{String(selected.fuelLimit)}</dd></div>
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Memory</dt><dd>{selected.memoryLimitMb} MB</dd></div>
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">ID</dt><dd className="font-mono text-xs">{selected.id}</dd></div>
                </dl>
              </>
            )}
          </CardContent>
        </Card>
      </div>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreate(event)}>
            <DialogHeader>
              <DialogTitle>New Wasm function</DialogTitle>
              <DialogDescription>Register a Wasm component with fuel and memory limits.</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="wasm-project">Project</FieldLabel>
                <select id="wasm-project" name="projectId" className={selectClass} value={projectId} onChange={(e) => setProjectId(e.target.value)} required>
                  {projects.map((project) => (
                    <option key={project.id} value={project.id}>{project.name}</option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="wasm-name">Name</FieldLabel>
                <Input id="wasm-name" name="name" required placeholder="token-hasher" disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="wasm-image">OCI Wasm reference</FieldLabel>
                <Input id="wasm-image" name="imageRef" required placeholder="ghcr.io/org/app.wasm:v1" disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="wasm-fuel">Fuel limit</FieldLabel>
                <Input id="wasm-fuel" name="fuelLimit" defaultValue="1000000000" disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="wasm-mem">Memory (MB)</FieldLabel>
                <Input id="wasm-mem" name="memoryLimitMb" type="number" defaultValue={64} disabled={busy} />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={busy}>Cancel</Button>
              <Button type="submit" disabled={busy}>
                {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {busy ? 'Creating…' : 'Create function'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  )
}