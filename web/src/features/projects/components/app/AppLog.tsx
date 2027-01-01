import { useEffect, useState } from 'react'
import { Send } from 'lucide-react'
import { Link } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import '../../../../shared/i18n/outside'
import type { Workload } from '../../../../gen/v1/workload_pb'
import { useLocale } from '../../../../shared/i18n'
import { LayerCard } from '../../../../shared/ui/LayerCard'
import { LogViewer } from '../../../../shared/ui/LogViewer'
import { idleTime } from '../../lib/idle'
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
  const asleep = app.status === 'asleep' && lines
  const text = [...(lines ?? []), ...(asleep ? [t('idle.logLast', { time: idleTime(t, app.idle?.seconds ?? 0) })] : [])].join('\n')
  return (
    <LayerCard title={t('ui.logs')} description={t('app.logHint')} actions={<Button asChild variant="outline" size="sm"><Link to="/observability/outside"><Send data-icon="inline-start" aria-hidden />{t('drains.keep')}</Link></Button>}>
      {error ? <p role="alert" className="mb-4 text-sm text-err">{error}</p> : null}
      {asleep ? <p role="status" className="mb-4 text-sm text-fg">{t('idle.logs')}</p> : null}
      <LogViewer label={t('ui.logs')} text={text} loading={!lines && !error} emptyMessage={t('appDetail.summary.logsEmpty')} maxHeightClass="max-h-[60vh]" />
      <p className="mt-4 text-sm text-fg-faint">{t('appDetail.summary.logsRetention')}</p>
    </LayerCard>
  )
}
