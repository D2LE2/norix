import { useEffect, useState } from 'react'
import { ChevronRight, Loader2Icon } from 'lucide-react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import type { ManagedDatabase } from '../../../gen/v1/database_pb'
import { listManagedDatabases } from '../services/databases-api'
import { useLocale } from '../../../shared/i18n'
import { dbStatus, dbStatusVariant, engineLabel } from '../lib/database-display'

export function DatabaseDetailPage() {
  const { t } = useLocale()
  const { databaseId = '' } = useParams()
  const navigate = useNavigate()
  const [database, setDatabase] = useState<ManagedDatabase | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setError('')
      setLoading(true)
      try {
        const items = await listManagedDatabases('')
        if (!cancelled) {
          const found = items.find((item) => item.id === databaseId) ?? null
          setDatabase(found)
        }
      } catch (cause) {
        if (!cancelled) {
          setError(cause instanceof Error ? cause.message : 'Could not load database')
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    const timer = window.setInterval(() => {
      void listManagedDatabases('')
        .then((items) => {
          const found = items.find((item) => item.id === databaseId) ?? null
          setDatabase(found)
        })
        .catch(() => { /* keep */ })
    }, 5000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [databaseId])

  if (loading && !database) {
    return (
      <section className="flex flex-col gap-4">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2Icon className="size-4 animate-spin" aria-hidden />
          <span>{t('common.loading')}</span>
        </div>
      </section>
    )
  }

  if (!database) {
    return (
      <section className="flex flex-col gap-4">
        <p className="text-sm text-muted-foreground">{error || t('databases.notFound')}</p>
        <Button type="button" variant="outline" onClick={() => navigate('/databases')}>
          {t('common.back')}
        </Button>
      </section>
    )
  }

  const status = dbStatus(database)

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3">
        <nav className="flex flex-wrap items-center gap-1 text-sm text-muted-foreground" aria-label="Breadcrumb">
          <Link className="hover:text-foreground" to="/databases">
            {t('nav.databases')}
          </Link>
          <ChevronRight className="size-3.5" aria-hidden />
          <span className="font-medium text-foreground">{database.name}</span>
        </nav>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-2xl font-semibold tracking-tight">{database.name}</h1>
          <Badge variant={dbStatusVariant(status)}>{status}</Badge>
        </div>
        <p className="text-sm text-muted-foreground">
          {engineLabel(database.engine)}
          {database.hostPort ? ` · port ${database.hostPort}` : ''}
        </p>
      </header>

      <Card>
        <CardContent className="flex flex-col gap-2 pt-6 text-sm">
          <code className="block break-all rounded-lg border bg-muted/40 p-2 font-mono text-xs">
            {database.connectionUri ||
              'Connection URI appears when status is ready (password redacted).'}
          </code>
          <p className="text-muted-foreground">
            volume {database.volumePath || '—'} · container {database.containerId || '—'}
          </p>
        </CardContent>
      </Card>

      <div className="grid gap-3 sm:grid-cols-2">
        <Card size="sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Backups</CardTitle>
            <CardDescription>On-demand from the API / Ops</CardDescription>
          </CardHeader>
          <CardContent>
            <p className="text-sm text-muted-foreground">Dumps via docker exec into the engine</p>
          </CardContent>
        </Card>
        <Card size="sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Persistent volumes</CardTitle>
            <CardDescription>Named Docker volume on the pinned node</CardDescription>
          </CardHeader>
          <CardContent>
            <p className="text-sm text-muted-foreground">Not cross-node replicated</p>
          </CardContent>
        </Card>
      </div>
    </section>
  )
}