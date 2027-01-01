import { useCallback, useState, type ReactNode } from 'react'
import { Plus } from 'lucide-react'
import { Link, Navigate, useNavigate } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { Sandbox, SandboxSnapshot, SandboxTemplate, SandboxVolume } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { MIB } from '../../../shared/lib/size'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge, type StatusTone } from '../../../shared/ui/StatusBadge'
import { sizeLabel } from '../../databases/lib/database-display'
import { listProjects } from '../../projects/services/projects-api'
import { baseName, endsIn, groupTemplates, templateState } from '../lib/saved'
import { deleteSnapshot, deleteVolume, getTemplate, listSandboxes, listSnapshots, listTemplates, listVolumes } from '../services/sandboxes-api'
import { useOutside } from './SandboxCopies'
import { SandboxTabs, useRole } from './SandboxTabs'
import { TemplateForm } from './TemplateForm'
import { VolumeForm } from './VolumeForm'

type Data = { templates: SandboxTemplate[]; snapshots: SandboxSnapshot[]; volumes: SandboxVolume[]; sandboxes: Sandbox[]; projects: Project[] }
type Gone = { name: string; body: 'saved.copyBody' | 'saved.volumeBody'; remove: () => Promise<unknown> }

/** What a new sandbox starts from: the form opens with it. */
export type StartFrom = { projectId: string; value: string }

/** Templates, copies and volumes: what stays when a sandbox ends (#451). */
export function SavedPage() {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const { isAdmin } = useRole()
  const outside = useOutside()
  const [data, setData] = useState<Data | null>(null)
  const [error, setError] = useState('')
  const [making, setMaking] = useState<'template' | 'volume' | SandboxVolume | null>(null)
  const [deleting, setDeleting] = useState<Gone | null>(null)

  const refresh = useCallback(async () => {
    try {
      const [listed, snapshots, volumes, { sandboxes }, projects] = await Promise.all([listTemplates(), listSnapshots(), listVolumes(), listSandboxes(), listProjects()])
      // Only the whole template has its output, which says the step.
      const templates = await Promise.all(listed.map((item) => (item.state === 'building' ? getTemplate(item.id).then((whole) => whole ?? item, () => item) : item)))
      setData({ templates, snapshots, volumes, sandboxes, projects })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, 5000)

  if (!isAdmin) return <Navigate to="/sandboxes" replace />

  const project = (id: string) => (data && data.projects.length > 1 ? data.projects.find((item) => item.id === id)?.name : '')
  const start = (projectId: string, value: string) => navigate('/sandboxes', { state: { from: { projectId, value } satisfies StartFrom } })
  const canMake = !!data?.projects.length

  return (
    <SandboxTabs subtitle={t('saved.subtitle')}>
      {error ? <ErrorState what={t('sandboxes.tab.saved')} message={error} onRetry={() => void refresh()} /> : null}
      {!data ? (error ? null : <LoadingRows rows={4} columns={4} />) : (
        <>
          <Saved
            title={t('saved.templates')} hint={t('saved.templatesHint')} none={t('saved.templatesNone')}
            action={canMake ? <Button type="button" variant="outline" onClick={() => setMaking('template')}><Plus data-icon="inline-start" aria-hidden />{t('template.new')}</Button> : null}
            columns={[t('ui.name'), t('ui.state'), t('sandboxes.starts')]}
            rows={groupTemplates(data.templates).map(({ key, newest, usable }) => {
              const state = templateState(t, newest)
              return (
                <tr key={key}>
                  <td className="nx-cell-primary"><Name to={`/sandboxes/templates/${newest.projectId}/${newest.name}`} name={newest.name} more={[t('saved.version', { n: newest.version }), project(newest.projectId)]} /></td>
                  <td data-label={t('ui.state')}><State tone={state.tone} label={state.label} problem={newest.state === 'failed' ? [apiError(newest.message), usable ? t('saved.still', { n: usable.version }) : ''].join(' ').trim() : ''} /></td>
                  <td data-label={t('sandboxes.starts')}><span className="[overflow-wrap:anywhere]">{baseName(t, newest.base)}</span></td>
                  <td className="nx-cell-actions">{usable ? <Button type="button" size="sm" variant="outline" aria-label={t('saved.useNamed', { name: newest.name })} onClick={() => start(newest.projectId, `t:${newest.name}`)}>{t('saved.use')}</Button> : null}</td>
                </tr>
              )
            })}
          />
          <Saved
            title={t('saved.copies')} hint={t('saved.copiesHint')} none={t('saved.copiesNone')}
            columns={[t('ui.name'), t('saved.keeps'), t('saved.where'), t('saved.ends')]}
            rows={data.snapshots.map((item) => {
              const nodes = (item.nodeNames.length ? item.nodeNames : [item.nodeName]).filter(Boolean).join(', ') || '—'
              const ready = item.state === 'ready'
              return (
                <tr key={item.id}>
                  <td className="nx-cell-primary"><Name name={item.name} more={[project(item.projectId)]} /></td>
                  <td data-label={t('saved.keeps')}>{ready ? `${t(item.memory ? 'saved.keeps.all' : 'saved.keeps.files')} · ${sizeLabel(item.sizeBytes)}` : <State tone={item.state === 'failed' ? 'err' : 'busy'} label={t(item.state === 'failed' ? 'saved.copyFailed' : 'saved.copying')} problem={item.state === 'failed' ? apiError(item.message) : ''} />}</td>
                  <td data-label={t('saved.where')}><span className="[overflow-wrap:anywhere]">{item.outside ? t('saved.also', { nodes, place: outside || t('sandboxes.copy.place') }) : nodes}</span></td>
                  <td data-label={t('saved.ends')}>{endsIn(t, item.expiresAt)}</td>
                  <td className="nx-cell-actions">{item.state === 'creating' ? null : (
                    <div className="flex justify-end gap-2">
                      {ready ? <Button type="button" size="sm" variant="outline" aria-label={t('saved.useNamed', { name: item.name })} onClick={() => start(item.projectId, `c:${item.id}`)}>{t('saved.use')}</Button> : null}
                      <Button type="button" size="sm" variant="ghost" className="text-err" aria-label={t('saved.deleteNamed', { name: item.name })} onClick={() => setDeleting({ name: item.name, body: 'saved.copyBody', remove: () => deleteSnapshot(item.id) })}>{t('common.delete')}</Button>
                    </div>
                  )}</td>
                </tr>
              )
            })}
          />
          <Saved
            title={t('saved.volumes')} hint={t('saved.volumesHint')} none={t('saved.volumesNone')}
            action={canMake ? <Button type="button" variant="outline" onClick={() => setMaking('volume')}><Plus data-icon="inline-start" aria-hidden />{t('saved.newVolume')}</Button> : null}
            columns={[t('ui.name'), t('saved.where'), t('saved.size'), t('saved.usedBy')]}
            rows={data.volumes.map((item) => {
              const user = data.sandboxes.find((sandbox) => sandbox.projectId === item.projectId && sandbox.name === item.usedBy)
              const free = item.state === 'ready' && !item.usedBy
              return (
                <tr key={item.id}>
                  <td className="nx-cell-primary"><Name name={item.name} more={[project(item.projectId)]} /></td>
                  <td data-label={t('saved.where')}><span className="[overflow-wrap:anywhere]">{t('saved.for', { tier: t(item.tier === 'microvm' ? 'sandboxes.tier.microvm' : 'saved.forContainer'), node: item.nodeName })}</span></td>
                  <td data-label={t('saved.size')}>{sizeLabel(item.sizeMb * MIB)}</td>
                  <td data-label={t('saved.usedBy')}>{item.state !== 'ready' ? <StatusBadge tone="busy" label={t(item.state === 'deleting' ? 'saved.deleting' : 'saved.creating')} /> : user ? <Link to={`/sandboxes/${user.id}`} className="inline-flex min-h-6 items-center text-brand-text hover:underline [overflow-wrap:anywhere]">{user.name}</Link> : item.usedBy || t('saved.nobody')}</td>
                  <td className="nx-cell-actions">
                    {free ? (
                      <div className="flex justify-end gap-2">
                        <Button type="button" size="sm" variant="outline" aria-label={t('saved.duplicateNamed', { name: item.name })} onClick={() => setMaking(item)}>{t('saved.duplicate')}</Button>
                        <Button type="button" size="sm" variant="ghost" className="text-err" aria-label={t('saved.deleteNamed', { name: item.name })} onClick={() => setDeleting({ name: item.name, body: 'saved.volumeBody', remove: () => deleteVolume(item.id) })}>{t('common.delete')}</Button>
                      </div>
                    ) : null}
                  </td>
                </tr>
              )
            })}
          />
          <Dialog open={!!making} onOpenChange={() => setMaking(null)}>
            <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
              {making === 'template' ? <TemplateForm projects={data.projects} templates={data.templates} onClose={() => setMaking(null)} onDone={(projectId, name) => navigate(`/sandboxes/templates/${projectId}/${name}`)} />
                : making ? <VolumeForm projects={data.projects} from={making === 'volume' ? undefined : making} onClose={() => setMaking(null)} onDone={() => { setMaking(null); void refresh() }} /> : null}
            </DialogContent>
          </Dialog>
          <ConfirmDestructiveDialog
            open={!!deleting}
            onOpenChange={() => setDeleting(null)}
            title={t('saved.deleteTitle', { name: deleting?.name ?? '' })}
            description={deleting ? t(deleting.body) : ''}
            confirmText={deleting?.body === 'saved.volumeBody' ? deleting.name : undefined}
            actionLabel={t('common.delete')}
            onConfirm={() => deleting?.remove() ?? Promise.resolve()}
            success={t('saved.deleted', { name: deleting?.name ?? '' })}
            onDone={refresh}
          />
        </>
      )}
    </SandboxTabs>
  )
}

function Saved({ title, hint, none, action, columns, rows }: { title: string; hint: string; none: string; action?: ReactNode; columns: string[]; rows: ReactNode[] }) {
  const { t } = useLocale()
  return (
    <LayerCard flush={rows.length > 0} title={title} description={hint} actions={action}>
      {rows.length ? (
        <table className="nx-table nx-table--stack">
          <thead>
            <tr>
              {columns.map((column) => <th key={column} scope="col">{column}</th>)}
              <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
            </tr>
          </thead>
          <tbody>{rows}</tbody>
        </table>
      ) : <p className="max-w-[70ch] text-sm text-fg-dim">{none}</p>}
    </LayerCard>
  )
}

function Name({ name, to, more }: { name: string; to?: string; more: (string | undefined)[] }) {
  const under = more.filter(Boolean).join(' · ')
  return (
    <div className="min-w-0 [overflow-wrap:anywhere]">
      {to ? <Link to={to} className="flex min-h-6 items-center hover:underline">{name}</Link> : name}
      {under ? <span className="block text-xs font-normal text-fg-dim">{under}</span> : null}
    </div>
  )
}

function State({ tone, label, problem }: { tone: StatusTone; label: string; problem?: string }) {
  return (
    <div>
      <StatusBadge tone={tone} label={label} />
      {problem ? <p className="mt-1 max-w-[44ch] text-xs text-err [overflow-wrap:anywhere]">{problem}</p> : null}
    </div>
  )
}
