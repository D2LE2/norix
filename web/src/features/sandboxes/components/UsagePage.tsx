import { useCallback, useState } from 'react'
import { ChartNoAxesColumn, Download } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { SandboxUsage } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { paginate, Pagination } from '../../../shared/ui/Pagination'
import { sizeLabel } from '../../databases/lib/database-display'
import { Options } from '../../outside/components/parts'
import { listProjects } from '../../projects/services/projects-api'
import { duration, usageCsv } from '../lib/usage'
import { listUsage } from '../services/sandboxes-api'
import { SandboxTabs } from './SandboxTabs'

type By = 'project' | 'sandbox' | 'day'

/** What the sandboxes used in the last 30 days, without prices (#451). */
export function UsagePage() {
  const { t, locale, apiError } = useLocale()
  const [by, setBy] = useState<By>('project')
  const [data, setData] = useState<{ by: By; usage: SandboxUsage[]; projects: Project[] } | null>(null)
  const [error, setError] = useState('')
  const [page, setPage] = useState(0)
  const [pageSize, setPageSize] = useState(25)

  const refresh = useCallback(async () => {
    try {
      const [usage, projects] = await Promise.all([listUsage(by), listProjects()])
      setData({ by, projects, usage: by === 'day' ? usage.sort((a, b) => b.day.localeCompare(a.day)) : usage })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [by, apiError])
  useRefresh(refresh, 60_000)

  const shown = data?.by === by ? data : null
  const project = (id: string) => data?.projects.find((item) => item.id === id)?.name ?? t('usage.projectGone')
  const name = (item: SandboxUsage) => (by === 'day' ? item.day : by === 'sandbox' ? item.sandboxName : project(item.projectId))
  const day = (value: string) => new Date(`${value}T00:00:00Z`).toLocaleDateString(locale, { timeZone: 'UTC', dateStyle: 'medium' })
  const columns = [t(`usage.${by}`), t('usage.running'), t('ui.cpu'), t('usage.memory'), t('sandboxes.sent'), t('sandboxes.received')]

  function download() {
    if (!shown) return
    const head = [...(by === 'sandbox' ? [t('usage.sandbox'), t('usage.project')] : [t(`usage.${by}`)]), ...['running', 'cpu', 'memory', 'sent', 'received'].map((key) => t(`usage.csv.${key}` as 'usage.csv.running'))]
    const rows = shown.usage.map((item) => [...(by === 'sandbox' ? [name(item), project(item.projectId)] : [name(item)]), item.runningSeconds / 3600, item.cpuSeconds / 3600, item.memoryGbHours, Number(item.sentBytes), Number(item.receivedBytes)])
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([usageCsv([head, ...rows])], { type: 'text/csv;charset=utf-8' }))
    link.download = `sandboxes-${by}.csv`
    link.click()
    URL.revokeObjectURL(link.href)
  }

  return (
    <SandboxTabs subtitle={t('usage.subtitle')} action={shown?.usage.length ? <Button type="button" variant="outline" onClick={download}><Download data-icon="inline-start" aria-hidden />{t('usage.download')}</Button> : null}>
      <Options name="by" title={t('usage.by')} value={by} onChange={(next) => { setBy(next as By); setPage(0) }} options={[{ value: 'project', label: t('usage.byProject') }, { value: 'sandbox', label: t('usage.bySandbox') }, { value: 'day', label: t('usage.byDay') }]} />
      {error ? <ErrorState what={t('sandboxes.tab.usage')} message={error} onRetry={() => void refresh()} /> : null}
      {!shown ? (error ? null : <LoadingRows rows={4} columns={5} />) : shown.usage.length ? (
        <LayerCard flush aria-label={t('sandboxes.tab.usage')}>
          <table className="nx-table nx-table--stack">
            <thead><tr>{columns.map((column) => <th key={column} scope="col">{column}</th>)}</tr></thead>
            <tbody>
              {paginate(shown.usage, page, pageSize).map((item) => (
                <tr key={item.sandboxId || item.projectId || item.day}>
                  <td className="nx-cell-primary">
                    <div className="min-w-0 [overflow-wrap:anywhere]">
                      {by === 'day' ? day(item.day) : name(item)}
                      {by === 'sandbox' ? <span className="block text-xs font-normal text-fg-dim">{project(item.projectId)}</span> : null}
                    </div>
                  </td>
                  <td data-label={columns[1]} className="tabular-nums">{duration(locale, item.runningSeconds)}</td>
                  <td data-label={columns[2]} className="tabular-nums">{duration(locale, item.cpuSeconds)}</td>
                  <td data-label={columns[3]} className="tabular-nums">{item.memoryGbHours.toLocaleString(locale, { maximumFractionDigits: 1 })} GB·h</td>
                  <td data-label={columns[4]} className="tabular-nums">{sizeLabel(item.sentBytes)}</td>
                  <td data-label={columns[5]} className="tabular-nums">{sizeLabel(item.receivedBytes)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <Pagination page={page} pageSize={pageSize} total={shown.usage.length} onPageChange={setPage} onPageSizeChange={(size) => { setPageSize(size); setPage(0) }} />
        </LayerCard>
      ) : <ResourceEmpty framed icon={<ChartNoAxesColumn />} title={t('usage.none')} description={t('usage.noneHint')} />}
    </SandboxTabs>
  )
}
