import { useCallback, useState } from 'react'
import { Plus, Send } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { AuditSink } from '../../../gen/v1/audit_pb'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { sessionStore } from '../../auth/services/session'
import { deleteSink, listSinks, retrySink } from '../services/outside-api'
import { NotAllowed } from './AuditPage'
import { Back, SigningKey } from './parts'
import { SinkForm } from './SinkForm'

const REFRESH_MS = 5000

/** The systems that receive the audit log (#485). */
export function SinksPage() {
  const { t } = useLocale()
  const role = sessionStore.getUser()?.role
  if (role === Role.OWNER || role === Role.ADMIN) return <Sinks />
  return (
    <section className="flex flex-col gap-6">
      <h1 className="nx-title">{t('sinks.title')}</h1>
      <NotAllowed />
    </section>
  )
}

function Sinks() {
  const { t, apiError } = useLocale()
  const [sinks, setSinks] = useState<AuditSink[] | null>(null)
  const [error, setError] = useState('')
  const [adding, setAdding] = useState(false)
  const [key, setKey] = useState('')
  const [deleting, setDeleting] = useState<AuditSink | null>(null)
  const [trying, setTrying] = useState('')

  const refresh = useCallback(async () => {
    try {
      setSinks(await listSinks())
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, REFRESH_MS)
  const close = () => { setAdding(false); setKey('') }

  async function retry(sink: AuditSink) {
    setTrying(sink.id)
    try {
      await retrySink(sink)
      toast.success(t(sink.enabled ? 'sinks.retrying' : 'outside.started', { name: sink.name }))
      await refresh()
    } catch (cause) {
      toast.error(apiError(cause))
    }
    setTrying('')
  }

  return (
    <section className="flex flex-col gap-6">
      <Back to="/audit" label={t('nav.audit')} />
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h1 className="nx-title">{t('sinks.title')}</h1>
          <p className="text-sm text-fg-dim">{t('sinks.subtitle')}</p>
        </div>
        {sinks?.length ? <Button type="button" size="lg" onClick={() => setAdding(true)}><Plus data-icon="inline-start" aria-hidden />{t('outside.add')}</Button> : null}
      </header>
      {error ? <ErrorState what={t('sinks.title')} message={error} onRetry={() => void refresh()} /> : null}
      {!sinks ? (
        error ? null : <LoadingRows rows={3} columns={3} />
      ) : sinks.length ? (
        <LayerCard flush aria-label={t('sinks.title')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('outside.destination')}</th>
                <th scope="col">{t('ui.state')}</th>
                <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {sinks.map((sink) => (
                <tr key={sink.id}>
                  <td className="nx-cell-primary">
                    <div className="flex items-center gap-3">
                      <span className="nx-tile" aria-hidden><Send /></span>
                      <span className="min-w-0 [overflow-wrap:anywhere]">
                        <span className="block">{sink.name}</span>
                        <span className="block text-xs font-normal text-fg-dim">{t(`outside.kind.${sink.kind}` as MessageKey)} · {sink.target}</span>
                      </span>
                    </div>
                  </td>
                  <td data-label={t('ui.state')}><SinkState sink={sink} /></td>
                  <td className="nx-cell-actions">
                    <div className="flex flex-wrap justify-end gap-2 sm:flex-nowrap">
                      {!sink.enabled || sink.lastError ? <Button type="button" size="sm" variant="outline" disabled={!!trying} aria-label={sink.enabled ? t('sinks.retryNamed', { name: sink.name }) : undefined} onClick={() => void retry(sink)}>{t(sink.enabled ? 'sinks.retry' : 'outside.start')}</Button> : null}
                      <Button type="button" size="sm" variant="ghost" aria-label={t('outside.deleteNamed', { name: sink.name })} onClick={() => setDeleting(sink)}>{t('outside.delete')}</Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </LayerCard>
      ) : (
        <ResourceEmpty framed icon={<Send />} title={t('sinks.empty')} description={t('sinks.emptyHint')} actionLabel={t('outside.add')} onAction={() => setAdding(true)} />
      )}
      <Dialog open={adding || !!key} onOpenChange={(open) => { if (!open) close() }}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          {key ? <SigningKey value={key} onClose={close} /> : adding ? <SinkForm onClose={close} onAdded={(secret) => { if (secret) setKey(secret); else close(); void refresh() }} /> : null}
        </DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={!!deleting}
        onOpenChange={(open) => { if (!open) setDeleting(null) }}
        title={t('outside.deleteTitle', { name: deleting?.name ?? '' })}
        description={t('sinks.deleteBody')}
        actionLabel={t('outside.delete')}
        onConfirm={() => deleteSink(deleting?.id ?? '')}
        success={t('outside.deleted', { name: deleting?.name ?? '' })}
        onDone={refresh}
      />
    </section>
  )
}

function SinkState({ sink }: { sink: AuditSink }) {
  const { t, locale, apiError } = useLocale()
  const n = Number(sink.waiting).toLocaleString(locale)
  if (!sink.enabled) return <div><StatusBadge tone="idle" label={t('outside.state.stopped')} />{sink.waiting > 0n ? <p className="mt-1 text-xs text-fg-dim">{t('sinks.stoppedWaiting', { n })}</p> : null}</div>
  if (!sink.lastError) return <StatusBadge tone={sink.waiting > 0n ? 'busy' : 'ok'} label={sink.waiting > 0n ? t('sinks.state.sending', { n }) : t('sinks.state.ok')} />
  return (
    <div>
      <StatusBadge tone="err" label={t('sinks.state.missing', { n })} />
      <p className="mt-1 max-w-[44ch] text-xs text-err [overflow-wrap:anywhere]">{apiError(sink.lastError)} <span className="text-fg-dim">{t('sinks.kept')}</span></p>
    </div>
  )
}
