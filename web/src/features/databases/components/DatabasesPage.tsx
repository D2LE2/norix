import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { Database, Loader2Icon, Plus, Search } from 'lucide-react'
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
import type { Project } from '../../../gen/v1/workload_pb'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { listProjects } from '../../projects/services/projects-api'
import { createManagedDatabase, listManagedDatabases } from '../services/databases-api'
import {
  DB_CATALOG,
  dbStatus,
  dbStatusVariant,
  engineLabel,
  isDatabaseInProgress,
  timeLabel,
} from '../lib/database-display'
import { useLocale } from '../../../shared/i18n'

const LIST_POLL_MS = 5000

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

export function DatabasesPage() {
  const { t, locale, apiError } = useLocale()
  const navigate = useNavigate()
  const [projects, setProjects] = useState<Project[]>([])
  const [items, setItems] = useState<Awaited<ReturnType<typeof listManagedDatabases>>>([])
  const [projectId, setProjectId] = useState('')
  const [query, setQuery] = useState('')
  const [statusFilter, setStatusFilter] = useState('All')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [loading, setLoading] = useState(true)

  async function refresh(selectedProject = projectId) {
    const [projectItems, databases] = await Promise.all([
      listProjects(),
      listManagedDatabases(selectedProject),
    ])
    setProjects(projectItems)
    setItems(databases)
    if (!selectedProject && projectItems[0]) setProjectId(projectItems[0].id)
    setLoading(false)
  }

  useEffect(() => {
    void refresh().catch((cause) => {
      setError(apiError(cause))
      setLoading(false)
    })
  }, [])

  useEffect(() => {
    if (!projectId) return
    void listManagedDatabases(projectId).then(setItems).catch(() => { /* keep */ })
  }, [projectId])

  // Poll while any DB is still provisioning/deleting so list badges stay in sync with detail.
  useEffect(() => {
    const needsPoll = items.some((item) => isDatabaseInProgress(dbStatus(item)))
    if (!needsPoll) return
    const timer = window.setInterval(() => {
      void listManagedDatabases(projectId)
        .then(setItems)
        .catch(() => { /* keep */ })
    }, LIST_POLL_MS)
    return () => window.clearInterval(timer)
  }, [items, projectId])

  const filtered = useMemo(() => {
    return items.filter((item) => {
      if (query && !item.name.toLowerCase().includes(query.toLowerCase())) return false
      const status = dbStatus(item)
      if (statusFilter === 'Ready') return status === 'ready' || status === 'running'
      if (statusFilter === 'Provisioning') return status === 'provisioning' || status === 'pending'
      if (statusFilter === 'Failed') return status === 'failed'
      return true
    })
  }, [items, query, statusFilter])

  const active = items.filter((item) => {
    const status = dbStatus(item)
    return status === 'running' || status === 'ready'
  }).length

  async function onCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    setNotice('')
    const form = new FormData(event.currentTarget)
    try {
      const engineKey = String(form.get('engine') ?? 'postgres')
      const catalog = DB_CATALOG.find((item) => item.key === engineKey) ?? DB_CATALOG[0]
      const created = await createManagedDatabase({
        projectId: String(form.get('projectId') ?? projectId),
        name: String(form.get('name') ?? ''),
        engine: catalog.engine,
      })
      setNotice(t('databases.queued'))
      setModalOpen(false)
      await refresh(projectId)
      if (created?.id) navigate(`/databases/${created.id}`)
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  const metrics = [
    { label: t('databases.metric.count'), value: loading ? null : String(items.length) },
    { label: t('databases.metric.ready'), value: loading ? null : String(active) },
    {
      label: t('databases.metric.noBackup'),
      value: loading ? null : String(items.filter((item) => !item.lastBackupAt).length),
    },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="nx-title">{t('nav.databases')}</h1>
          <p className="text-sm text-muted-foreground">{t('databases.pageDesc')}</p>
        </div>
        <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
          <Plus data-icon="inline-start" />
          {t('databases.create')}
        </Button>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? (
        <p className="text-sm text-muted-foreground" role="status">
          {notice}
        </p>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-3">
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

      <Card>
        <CardHeader className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <CardTitle>{t('nav.databases')}</CardTitle>
            <CardDescription>
              {loading ? '…' : t(filtered.length === 1 ? 'common.oneResult' : 'common.manyResults', { count: filtered.length })}
            </CardDescription>
          </div>
          <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center">
            <label className="relative flex w-full max-w-xs items-center sm:w-48">
              <Search className="pointer-events-none absolute left-2.5 size-4 text-muted-foreground" aria-hidden />
              <Input
                className="pl-8"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                aria-label={t('databases.find')}
                placeholder={t('databases.findHint')}
                disabled={loading}
              />
            </label>
            <select
              aria-label={t('databases.byState')}
              className={selectClass}
              value={statusFilter}
              onChange={(event) => setStatusFilter(event.target.value)}
            >
              <option>{t('ui.all')}</option>
              <option>{t('databases.ready')}</option>
              <option>{t('databases.provisioning')}</option>
              <option>{t('ui.failed')}</option>
            </select>
            <select
              aria-label={t('ui.project')}
              className={cn(selectClass, 'sm:w-40')}
              value={projectId}
              onChange={(e) => setProjectId(e.target.value)}
            >
              <option value="" disabled>
                {t('ui.project')}
              </option>
              {projects.map((project) => (
                <option key={project.id} value={project.id}>
                  {project.name}
                </option>
              ))}
            </select>
          </div>
        </CardHeader>
        <CardContent>
          {loading ? (
            <div className="flex flex-col gap-2">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-full" />
            </div>
          ) : filtered.length === 0 ? (
            <ResourceEmpty
              icon={<Database />}
              title={t('databases.emptyTitle')}
              description={t('databases.emptyDesc')}
              actionLabel={t('databases.emptyCta')}
              onAction={() => setModalOpen(true)}
            />
          ) : (
            <>
              <p className="mb-3 text-sm text-muted-foreground">{t('common.openResourceHint')}</p>
              <div className="overflow-x-auto rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('ui.name')}</TableHead>
                      <TableHead>{t('ui.state')}</TableHead>
                      <TableHead>{t('databases.engine')}</TableHead>
                      <TableHead>{t('databases.lastBackup')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filtered.map((item) => {
                      const status = dbStatus(item)
                      return (
                        <TableRow
                          key={item.id}
                          className="cursor-pointer"
                          onClick={() => navigate(`/databases/${item.id}`)}
                        >
                          <TableCell>
                            <div className="flex flex-col gap-0.5">
                              <span className="font-medium">{item.name}</span>
                              <span className="font-mono text-xs text-muted-foreground">{item.id}</span>
                            </div>
                          </TableCell>
                          <TableCell>
                            <Badge variant={dbStatusVariant(status)}>{status}</Badge>
                          </TableCell>
                          <TableCell>{engineLabel(item.engine)}</TableCell>
                          <TableCell>
                            {item.lastBackupAt
                              ? timeLabel(item.lastBackupAt, locale)
                              : t('databases.noBackupYet')}
                          </TableCell>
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
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreate(event)}>
            <DialogHeader>
              <DialogTitle>{t('databases.create')}</DialogTitle>
              <DialogDescription>{t('databases.createDesc')}</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="db-project">{t('ui.project')}</FieldLabel>
                <select
                  id="db-project"
                  name="projectId"
                  className={selectClass}
                  value={projectId}
                  onChange={(e) => setProjectId(e.target.value)}
                  required
                >
                  {projects.map((project) => (
                    <option key={project.id} value={project.id}>
                      {project.name}
                    </option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="db-engine">{t('databases.engine')}</FieldLabel>
                <select id="db-engine" name="engine" className={selectClass} defaultValue="postgres">
                  {DB_CATALOG.map((item) => (
                    <option key={item.key} value={item.key}>
                      {item.label}
                    </option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="db-name">{t('ui.name')}</FieldLabel>
                <Input id="db-name" name="name" required placeholder="app-db" disabled={busy} />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={busy}>
                {t('ui.cancel')}
              </Button>
              <Button type="submit" disabled={busy}>
                {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {busy ? t('ui.creating') : t('ui.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  )
}