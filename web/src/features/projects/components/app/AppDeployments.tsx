import { useCallback, useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { useLocale, type MessageKey } from '../../../../shared/i18n'
import { relativeAge } from '../../../../shared/lib/format'
import { ConfirmDestructiveDialog } from '../../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../../shared/ui/LayerCard'
import { LogViewer } from '../../../../shared/ui/LogViewer'
import { ErrorState, LoadingRows } from '../../../../shared/ui/States'
import { StatusBadge } from '../../../../shared/ui/StatusBadge'
import { fromGit, listAppDeployments, type AppDeployment } from '../../services/app-page-api'
import { getBuildLogs, rollbackWorkload } from '../../services/projects-api'
import type { AppSectionProps } from './parts'

const STATES: Record<string, MessageKey> = {
  running: 'app.deploy.worked',
  pending: 'tasks.now',
  deploying: 'tasks.now',
  replaced: 'home.replaced',
}
const SOURCES: Record<string, MessageKey> = { rollback: 'app.deploy.rollback', 'auto-rollback': 'app.deploy.autoRollback' }

/** Each deployment makes a version, and a version that worked can come back. */
export function DeploymentTable({ app, canDeploy, limit, onChanged }: Pick<AppSectionProps, 'app' | 'canDeploy'> & { limit?: number; onChanged: () => void }) {
  const { t, apiError } = useLocale()
  const [items, setItems] = useState<AppDeployment[] | null>(null)
  const [error, setError] = useState('')
  const [back, setBack] = useState<AppDeployment | null>(null)
  const id = app.id

  const refresh = useCallback(async () => {
    try {
      setItems(await listAppDeployments(id))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [id, apiError])

  // The page reads the app every few seconds: its deployments change only with it.
  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    return () => window.clearTimeout(first)
  }, [refresh, app.status, app.desiredGeneration, app.ready])

  if (error) return <ErrorState what={t('application.menu.deployments')} message={error} onRetry={() => void refresh()} />
  if (!items) return <LoadingRows rows={3} />
  if (!items.length) return <p className="text-sm text-fg-dim">{t('appDetail.release.empty')}</p>
  return (
    <div className="nx-card">
      <div className="nx-well nx-well--flush">
        <table className="nx-table nx-table--stack">
          <thead>
            <tr>
              <th scope="col">{t('app.deploy.version')}</th>
              <th scope="col">{t('ui.state')}</th>
              <th scope="col">{t('app.deploy.what')}</th>
              <th scope="col">{t('app.deploy.started')}</th>
              <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
            </tr>
          </thead>
          <tbody>
            {items.slice(0, limit).map((item) => (
              <tr key={item.id}>
                <td className="nx-cell-primary">{item.version ? t('appDetail.release.number', { number: item.version }) : t('app.deploy.noVersion')}</td>
                <td data-label={t('ui.state')}>
                  {item.live ? (
                    <StatusBadge status="running" label={t('app.deploy.live')} />
                  ) : (
                    <StatusBadge
                      status={item.status}
                      tone={['running', 'replaced'].includes(item.status) ? 'idle' : undefined}
                      label={STATES[item.status] ? t(STATES[item.status]) : undefined}
                    />
                  )}
                </td>
                <td data-label={t('app.deploy.what')}>
                  <span className="min-w-0">
                    <span className="nx-mono text-xs [overflow-wrap:anywhere]">{item.image || '—'}</span>
                    {SOURCES[item.source] ? <span className="block text-xs text-fg-faint">{t(SOURCES[item.source])}</span> : null}
                  </span>
                </td>
                <td data-label={t('app.deploy.started')}>{relativeAge(t, item.at)}</td>
                <td className="nx-cell-actions">
                  {item.release_id && !item.live && ['running', 'stopped'].includes(item.status) ? (
                    <Button type="button" variant="outline" size="sm" disabled={!canDeploy} onClick={() => setBack(item)}>
                      {t('appDetail.release.go')}
                    </Button>
                  ) : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <ConfirmDestructiveDialog
        open={!!back}
        onOpenChange={(open) => { if (!open) setBack(null) }}
        title={t('appDetail.release.ask')}
        description={t('appDetail.release.body')}
        actionLabel={t('appDetail.release.go')}
        onConfirm={async () => { if (back) await rollbackWorkload(id, back.release_id) }}
        success={t('appDetail.release.going')}
        onDone={() => {
          onChanged()
          return refresh()
        }}
      />
    </div>
  )
}

export function AppDeployments({ app, canDeploy, onChanged }: Pick<AppSectionProps, 'app' | 'canDeploy'> & { onChanged: () => void }) {
  return (
    <>
      {fromGit(app) ? <BuildLog key={app.latestBuildId} buildId={app.latestBuildId} building={app.status === 'building'} /> : null}
      <DeploymentTable app={app} canDeploy={canDeploy} onChanged={onChanged} />
    </>
  )
}

function BuildLog({ buildId, building }: { buildId: string; building: boolean }) {
  const { t, apiError } = useLocale()
  const [lines, setLines] = useState<string[] | null>(null)
  useEffect(() => {
    if (!buildId) return
    let cancelled = false
    const look = () =>
      getBuildLogs(buildId, 300).then(
        (result) => { if (!cancelled) setLines(result.lines) },
        (cause) => { if (!cancelled) setLines([apiError(cause)]) },
      )
    void look()
    const timer = building ? window.setInterval(() => void look(), 2000) : undefined
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [buildId, building, apiError])
  return (
    <LayerCard title={t('appDetail.build.title')} description={building ? t('appDetail.build.running') : undefined}>
      <LogViewer
        label={t('appDetail.build.title')}
        text={(lines ?? []).join('\n')}
        loading={!!buildId && !lines}
        emptyMessage={t(buildId ? 'appDetail.build.empty' : 'appDetail.build.no')}
        maxHeightClass="max-h-96"
      />
    </LayerCard>
  )
}
