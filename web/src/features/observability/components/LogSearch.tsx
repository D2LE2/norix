import { useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { Search } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { LogSegment } from '../../../gen/v1/metrics_pb'
import { useLocale } from '../../../shared/i18n'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState } from '../../../shared/ui/States'
import { listProjects, listWorkloads } from '../../projects/services/projects-api'
import { searchLogs } from '../services/observability-api'

/** Looks for a text in the logs of every app. It asks the server only when the person sends it. */
export function LogSearch() {
  const { t, apiError } = useLocale()
  const [text, setText] = useState('')
  const [lines, setLines] = useState<LogSegment[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [names, setNames] = useState(new Map<string, string>())

  async function search(event?: FormEvent) {
    event?.preventDefault()
    if (!text.trim()) return
    setBusy(true)
    try {
      const found = await searchLogs(text.trim())
      if (found.some((line) => line.workloadId && !names.has(line.workloadId))) {
        const projects = await listProjects()
        const apps = await Promise.all(projects.map((project) => listWorkloads(project.id)))
        setNames(new Map(apps.flat().map((app) => [app.id, app.name])))
      }
      setLines(found)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  return (
    <LayerCard title={t('metrics.search')} description={t('metrics.searchHint')} wellClassName="flex flex-col gap-4">
      <form role="search" className="flex flex-wrap gap-2" onSubmit={(event) => void search(event)}>
        <Input className="min-w-40 flex-1" value={text} onChange={(event) => setText(event.target.value)} aria-label={t('metrics.searchText')} placeholder={t('metrics.searchExample')} />
        <Button type="submit" variant="outline" disabled={busy || !text.trim()}>
          <Search data-icon="inline-start" aria-hidden />
          {busy ? t('ui.loading') : t('metrics.searchGo')}
        </Button>
      </form>
      {error ? <ErrorState what={t('metrics.logs')} message={error} onRetry={() => void search()} /> : null}
      {!error && lines ? (
        <div role="status" className="flex flex-col gap-3">
          <p className="text-sm text-fg-dim">
            {lines.length === 0 ? t('metrics.searchNone') : lines.length === 1 ? t('metrics.searchOne') : t('metrics.searchCount', { n: lines.length })}
          </p>
          {lines.length ? (
            <ul className="max-h-96 divide-y divide-[var(--nx-divider)] overflow-auto">
              {lines.map((line, index) => {
                const name = names.get(line.workloadId)
                return (
                  <li key={`${line.id}-${index}`} className="flex flex-col gap-0.5 py-2">
                    <span className="text-xs text-fg-dim">
                      {name ? <Link className="font-medium text-brand-text hover:underline" to={`/projects/${line.projectId}/workloads/${line.workloadId}/logs`}>{name}</Link> : null}
                      {name ? ' · ' : null}
                      {new Date(Number(line.timestamp) * 1000).toLocaleString()}
                    </span>
                    <span className="font-mono text-xs [overflow-wrap:anywhere]">{line.body}</span>
                  </li>
                )
              })}
            </ul>
          ) : null}
        </div>
      ) : null}
    </LayerCard>
  )
}
