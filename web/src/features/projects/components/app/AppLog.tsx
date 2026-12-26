import { useEffect, useState } from 'react'
import type { Workload } from '../../../../gen/v1/workload_pb'
import { useLocale } from '../../../../shared/i18n'
import { LayerCard } from '../../../../shared/ui/LayerCard'
import { LogViewer } from '../../../../shared/ui/LogViewer'
import { getWorkloadLogs } from '../../services/projects-api'

/** What the app writes. The log of the build is with the deployments. */
export function AppLog({ app }: { app: Workload }) {
  const { t, apiError } = useLocale()
  const [lines, setLines] = useState<string[] | null>(null)
  const [error, setError] = useState('')
  const id = app.id
  useEffect(() => {
    let cancelled = false
    const look = () => {
      if (document.hidden) return
      getWorkloadLogs(id, 300).then(
        (found) => { if (!cancelled) { setLines(found); setError('') } },
        (cause) => { if (!cancelled) setError(apiError(cause)) },
      )
    }
    look()
    const timer = window.setInterval(look, 2000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [id, apiError])
  return (
    <LayerCard title={t('ui.logs')} description={t('app.logHint')}>
      {error ? <p role="alert" className="mb-3 text-sm text-err">{error}</p> : null}
      <LogViewer label={t('ui.logs')} text={(lines ?? []).join('\n')} loading={!lines && !error} emptyMessage={t('appDetail.summary.logsEmpty')} maxHeightClass="max-h-[60vh]" />
      <p className="mt-3 text-sm text-fg-faint">{t('appDetail.summary.logsRetention')}</p>
    </LayerCard>
  )
}
