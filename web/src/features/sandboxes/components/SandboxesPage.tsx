import { useCallback, useState } from 'react'
import { Link } from 'react-router-dom'
import { Boxes, Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { Sandbox } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { fetchControlPlaneStatus } from '../../../shared/lib/status'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { listProjects } from '../../projects/services/projects-api'
import { templateLabel, timeLeft } from '../lib/sandbox'
import { listSandboxes } from '../services/sandboxes-api'
import { SandboxForm } from './SandboxForm'

type Data = { sandboxes: Sandbox[]; available: boolean; hosted: boolean; projects: Project[] }

export function SandboxesPage() {
  const { t, apiError } = useLocale()
  const [data, setData] = useState<Data | null>(null)
  const [error, setError] = useState('')
  const [creating, setCreating] = useState(false)

  const refresh = useCallback(async () => {
    try {
      const [found, projects, status] = await Promise.all([listSandboxes(), listProjects(), fetchControlPlaneStatus()])
      setData({ ...found, projects, hosted: !!status?.features?.hosted })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, 5000)

  const canCreate = !!data?.available && data.projects.length > 0
  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="nx-title">{t('nav.sandboxes')}</h1>
          <p className="text-sm text-fg-dim">{t('sandboxes.subtitle')}</p>
        </div>
        {canCreate && data.sandboxes.length ? (
          <Button type="button" size="lg" onClick={() => setCreating(true)}><Plus data-icon="inline-start" aria-hidden />{t('sandboxes.create')}</Button>
        ) : null}
      </header>
      {error ? <ErrorState what={t('nav.sandboxes')} message={error} onRetry={() => void refresh()} /> : null}
      {!data ? (
        error ? null : <LoadingRows rows={3} columns={3} />
      ) : data.sandboxes.length ? (
        <div className="nx-card">
          <div className="nx-well nx-well--flush">
            <table className="nx-table nx-table--stack">
              <thead>
                <tr>
                  <th scope="col">{t('ui.name')}</th>
                  <th scope="col">{t('sandboxes.startsWith')}</th>
                  <th scope="col">{t('sandboxes.duration')}</th>
                </tr>
              </thead>
              <tbody>
                {data.sandboxes.map((item) => {
                  const left = timeLeft(item.expiresAt)
                  return (
                    <tr key={item.id}>
                      <td className="nx-cell-primary">
                        <Link to={`/sandboxes/${item.id}`} className="flex items-center gap-3 hover:underline">
                          <span className="nx-tile" aria-hidden><Boxes /></span>
                          <span className="min-w-0 [overflow-wrap:anywhere]">
                            {item.name}
                            <span className="block text-xs font-normal text-fg-faint">{data.projects.find((project) => project.id === item.projectId)?.name}</span>
                          </span>
                        </Link>
                      </td>
                      <td data-label={t('sandboxes.startsWith')}>{t(templateLabel(item.template))}</td>
                      <td data-label={t('sandboxes.duration')}>{t(left.key, { n: left.n })}</td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        </div>
      ) : data.hosted && !data.available ? (
        <ResourceEmpty framed icon={<Boxes />} title={t('sandboxes.hostedTitle')} description={t('sandboxes.hostedDesc')} actionLabel={t('sandboxes.offAction')} actionHref="https://github.com/D2LE2/norix/blob/main/docs/user/hosted-mode.md" />
      ) : !data.available ? (
        <ResourceEmpty framed icon={<Boxes />} title={t('sandboxes.offTitle')} description={t('sandboxes.offDesc')} actionLabel={t('sandboxes.offAction')} actionHref="https://github.com/D2LE2/norix/blob/main/docs/user/sandboxes.md" />
      ) : !canCreate ? (
        <ResourceEmpty framed icon={<Boxes />} title={t('sandboxes.emptyTitle')} description={t('ui.projectFirst')} actionLabel={t('network.emptyAction')} actionHref="/projects" />
      ) : (
        <ResourceEmpty framed icon={<Boxes />} title={t('sandboxes.emptyTitle')} description={t('sandboxes.emptyDesc')} actionLabel={t('sandboxes.create')} onAction={() => setCreating(true)} />
      )}
      <Dialog open={creating} onOpenChange={setCreating}>
        <DialogContent>{creating && data ? <SandboxForm projects={data.projects} onClose={() => setCreating(false)} /> : null}</DialogContent>
      </Dialog>
    </section>
  )
}
