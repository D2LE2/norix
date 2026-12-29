import { useCallback, useState } from 'react'
import { Plus, SquareFunction } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { WasmFunction } from '../../../gen/v1/wasm_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { listProjects } from '../../projects/services/projects-api'
import { deleteWasmFunction, listWasmFunctions } from '../services/wasm-api'
import { WasmForm } from './WasmForm'

const HELP: Record<string, MessageKey> = { ready: 'wasm.needsWasmtime', degraded: 'wasm.stoppedHelp', failed: 'wasm.failedHelp' }

export function WasmPage() {
  const { t, apiError } = useLocale()
  const [data, setData] = useState<{ functions: WasmFunction[]; projects: Project[] } | null>(null)
  const [error, setError] = useState('')
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState<WasmFunction | null>(null)

  const refresh = useCallback(async () => {
    try {
      const [functions, projects] = await Promise.all([listWasmFunctions(), listProjects()])
      setData({ functions, projects })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, 5000)

  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="nx-title">{t('nav.runtimes')}</h1>
          <p className="text-sm text-fg-dim">{t('wasm.subtitle')}</p>
        </div>
        {data?.functions.length ? (
          <Button type="button" size="lg" onClick={() => setCreating(true)}><Plus data-icon="inline-start" aria-hidden />{t('wasm.create')}</Button>
        ) : null}
      </header>
      {error ? <ErrorState what={t('nav.runtimes')} message={error} onRetry={() => void refresh()} /> : null}
      {!data ? (
        error ? null : <LoadingRows rows={3} columns={4} />
      ) : data.functions.length ? (
        <div className="nx-card">
          <div className="nx-well nx-well--flush">
            <table className="nx-table nx-table--stack">
              <thead>
                <tr>
                  <th scope="col">{t('ui.name')}</th>
                  <th scope="col">{t('wasm.file')}</th>
                  <th scope="col">{t('ui.state')}</th>
                  <th scope="col"><span className="sr-only">{t('common.delete')}</span></th>
                </tr>
              </thead>
              <tbody>
                {data.functions.map((item) => (
                  <tr key={item.id}>
                    <td className="nx-cell-primary">
                      <span className="flex items-center gap-3">
                        <span className="nx-tile" aria-hidden><SquareFunction /></span>
                        <span className="min-w-0 [overflow-wrap:anywhere]">
                          {item.name}
                          <span className="block text-xs font-normal text-fg-faint">{data.projects.find((project) => project.id === item.projectId)?.name}</span>
                        </span>
                      </span>
                    </td>
                    <td data-label={t('wasm.file')}><span className="font-mono text-xs [overflow-wrap:anywhere]">{item.imageRef}</span></td>
                    <td data-label={t('ui.state')}><div>
                      {/* `ready` is only a file on the node: nothing answers yet. */}
                      {item.status === 'ready' || item.status === 'degraded' ? <StatusBadge tone="warn" label={t('wasm.notAnswering')} /> : <StatusBadge status={item.status} />}
                      {HELP[item.status] ? <p className="mt-1 max-w-[44ch] text-xs text-fg-dim">{t(HELP[item.status])}</p> : null}
                    </div></td>
                    <td className="text-right">
                      <Button type="button" variant="outline" size="sm" aria-label={t('wasm.remove', { name: item.name })} onClick={() => setDeleting(item)}>{t('common.delete')}</Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ) : data.projects.length ? (
        <ResourceEmpty framed icon={<SquareFunction />} title={t('wasm.emptyTitle')} description={t('wasm.emptyDesc')} actionLabel={t('wasm.create')} onAction={() => setCreating(true)} />
      ) : (
        <ResourceEmpty framed icon={<SquareFunction />} title={t('wasm.emptyTitle')} description={t('ui.projectFirst')} actionLabel={t('network.emptyAction')} actionHref="/projects" />
      )}
      <Dialog open={creating} onOpenChange={setCreating}>
        <DialogContent>{creating && data ? <WasmForm projects={data.projects} onClose={() => setCreating(false)} onDone={refresh} /> : null}</DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={!!deleting}
        onOpenChange={(open) => { if (!open) setDeleting(null) }}
        title={t('wasm.removeTitle')}
        description={t('wasm.removeBody', { name: deleting?.name ?? '' })}
        actionLabel={t('common.delete')}
        onConfirm={() => deleteWasmFunction(deleting!.id)}
        success={t('wasm.removed', { name: deleting?.name ?? '' })}
        onDone={refresh}
      />
    </section>
  )
}
