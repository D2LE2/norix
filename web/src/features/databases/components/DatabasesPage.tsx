import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Database, Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { ManagedDatabase } from '../../../gen/v1/database_pb'
import { useLocale } from '../../../shared/i18n'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { useList } from '../../../shared/ui/useList'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { listProjects } from '../../projects/services/projects-api'
import { databaseState, engineLabel, timeLabel } from '../lib/database-display'
import { listManagedDatabases } from '../services/databases-api'

const REFRESH_MS = 4000

export function DatabasesPage() {
  const { t, locale, apiError } = useLocale()
  const [databases, setDatabases] = useState<ManagedDatabase[] | null>(null)
  const [projects, setProjects] = useState<Record<string, string>>({})
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    try {
      const [items, all] = await Promise.all([listManagedDatabases(), listProjects()])
      setDatabases(items)
      setProjects(Object.fromEntries(all.map((project) => [project.id, project.name])))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

  useEffect(() => {
    const look = () => {
      if (!document.hidden) void refresh()
    }
    const first = window.setTimeout(look)
    const timer = window.setInterval(look, REFRESH_MS)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
    }
  }, [refresh])

  const list = useList(databases ?? [], (item) => `${item.name} ${engineLabel(item.engine)} ${projects[item.projectId] ?? ''} ${item.environmentName}`, t('databases.search'))

  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="nx-title">{t('nav.databases')}</h1>
          <p className="text-sm text-fg-dim">{t('databases.pageDesc')}</p>
        </div>
        {databases?.length ? (
          <Button asChild size="lg">
            <Link to="/new?show=databases"><Plus data-icon="inline-start" aria-hidden />{t('databases.create')}</Link>
          </Button>
        ) : null}
      </header>
      {error ? <ErrorState what={t('nav.databases')} message={error} onRetry={() => void refresh()} /> : null}
      {!databases ? (
        error ? null : <LoadingRows rows={3} columns={4} />
      ) : databases.length ? (
        <div className="flex flex-col gap-4">
          {list.search}
          {list.nothing ?? (
            <div className="nx-card">
              <div className="nx-well nx-well--flush">
                <table className="nx-table nx-table--stack">
                  <thead>
                    <tr>
                      <th scope="col">{t('data.database.kind')}</th>
                      <th scope="col">{t('ui.state')}</th>
                      <th scope="col">{t('ui.project')}</th>
                      <th scope="col">{t('databases.lastBackup')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {list.shown.map((item) => {
                      const state = databaseState(item)
                      return (
                        <tr key={item.id}>
                          <td className="nx-cell-primary">
                            <Link to={`/databases/${item.id}`} className="group flex items-center gap-3">
                              <span className="nx-tile" aria-hidden><Database /></span>
                              <span className="min-w-0 [overflow-wrap:anywhere]">
                                <span className="block group-hover:underline">{item.name}</span>
                                <span className="block text-sm font-normal text-fg-dim">{engineLabel(item.engine)}</span>
                              </span>
                            </Link>
                          </td>
                          <td data-label={t('ui.state')}><StatusBadge status={state.status} label={state.label ? t(state.label) : undefined} /></td>
                          <td data-label={t('ui.project')} className="[overflow-wrap:anywhere]">
                            {projects[item.projectId] ? <Link to={`/projects/${item.projectId}`} className="hover:underline">{[projects[item.projectId], item.environmentName].filter(Boolean).join(' / ')}</Link> : '—'}
                          </td>
                          <td data-label={t('databases.lastBackup')}>{item.lastBackupAt ? timeLabel(item.lastBackupAt, locale) : t('databases.noBackupYet')}</td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
              {list.pages}
            </div>
          )}
        </div>
      ) : (
        <ResourceEmpty framed icon={<Database />} title={t('databases.emptyTitle')} description={t('databases.emptyDesc')} actionLabel={t('databases.create')} actionHref="/new?show=databases" />
      )}
    </section>
  )
}
