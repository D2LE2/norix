import { useCallback, useState } from 'react'
import { Bell, Plus } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { NotificationChannel, Project } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { listProjects } from '../../projects/services/projects-api'
import { EVENTS, KINDS, whenOf } from '../lib/channels'
import { deleteChannel, listChannels, testChannel } from '../services/notifications-api'
import { ChannelForm } from './ChannelForm'

const REFRESH_MS = 15_000

type Data = { channels: NotificationChannel[]; projects: Project[]; emailReady: boolean }

/** Where Norix writes when something fails. */
export function NotificationsPage() {
  const { t, apiError } = useLocale()
  const [data, setData] = useState<Data | null>(null)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<NotificationChannel | 'new' | null>(null)
  const [deleting, setDeleting] = useState<NotificationChannel | null>(null)
  const [testing, setTesting] = useState('')

  const refresh = useCallback(async () => {
    try {
      const [found, projects] = await Promise.all([listChannels(), listProjects()])
      setData({ channels: found.channels, emailReady: found.emailReady, projects })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, REFRESH_MS)

  async function test(channel: NotificationChannel) {
    setTesting(channel.id)
    try {
      await testChannel(channel.id)
      toast.success(t('notify.tested', { name: channel.name }))
      void refresh()
    } catch (cause) {
      toast.error(apiError(cause), { duration: 15_000 })
    } finally {
      setTesting('')
    }
  }

  const when = (channel: NotificationChannel) => {
    const answer = whenOf(channel.events)
    if (answer === 'failures') return t('notify.when.failures')
    if (answer === 'everything') return t('notify.when.everything')
    return EVENTS.filter((event) => channel.events.includes(event.value)).map((event) => t(event.label)).join(', ')
  }
  const kindOf = (channel: NotificationChannel) => {
    const kind = KINDS.find((item) => item.value === channel.kind)
    return kind ? t(kind.label) : channel.kind
  }

  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="nx-title">{t('shell.notifications')}</h1>
          <p className="text-sm text-fg-dim">{t('notify.subtitle')}</p>
        </div>
        {data?.channels.length ? (
          <Button type="button" size="lg" onClick={() => setEditing('new')}>
            <Plus data-icon="inline-start" aria-hidden />
            {t('notify.add')}
          </Button>
        ) : null}
      </header>
      {error ? <ErrorState what={t('shell.notifications')} message={error} onRetry={() => void refresh()} /> : null}
      {!data ? (
        error ? null : <LoadingRows rows={3} columns={4} />
      ) : data.channels.length ? (
        <LayerCard flush aria-label={t('shell.notifications')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('notify.destination')}</th>
                <th scope="col">{t('notify.kind')}</th>
                <th scope="col">{t('notify.when')}</th>
                <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {data.channels.map((channel) => (
                <tr key={channel.id}>
                  <td data-label={t('notify.destination')}>
                    <div>
                    <span className="block font-medium text-fg [overflow-wrap:anywhere]">{channel.name}</span>
                    <span className="block text-xs text-fg-dim [overflow-wrap:anywhere]">{channel.targetHint}</span>
                    {channel.lastError ? <span className="mt-1 block text-xs text-err">{t('notify.notArrived', { reason: apiError(channel.lastError) })}</span> : null}
                    </div>
                  </td>
                  <td data-label={t('notify.kind')}>{kindOf(channel)}</td>
                  <td data-label={t('notify.when')}>
                    <div>
                    {channel.enabled ? when(channel) : t('notify.paused')}
                    {channel.projectId ? <span className="block text-xs text-fg-dim">{t('notify.only', { name: data.projects.find((project) => project.id === channel.projectId)?.name ?? '—' })}</span> : null}
                    </div>
                  </td>
                  <td>
                    <div className="flex justify-end gap-1">
                      <Button type="button" size="sm" variant="outline" disabled={testing !== ''} aria-label={t('notify.testNamed', { name: channel.name })} onClick={() => void test(channel)}>{testing === channel.id ? t('notify.testing') : t('notify.test')}</Button>
                      <Button type="button" size="sm" variant="ghost" aria-label={t('notify.change', { name: channel.name })} onClick={() => setEditing(channel)}>{t('network.change')}</Button>
                      <Button type="button" size="sm" variant="ghost" aria-label={t('notify.deleteNamed', { name: channel.name })} onClick={() => setDeleting(channel)}>{t('common.delete')}</Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </LayerCard>
      ) : (
        <ResourceEmpty framed icon={<Bell />} title={t('notify.empty')} description={t('notify.emptyHint')} actionLabel={t('notify.add')} onAction={() => setEditing('new')} />
      )}

      <Dialog open={editing !== null} onOpenChange={(open) => { if (!open) setEditing(null) }}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          {editing && data ? (
            <ChannelForm channel={editing === 'new' ? undefined : editing} projects={data.projects} emailReady={data.emailReady} onClose={() => setEditing(null)} onDone={refresh} />
          ) : null}
        </DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={deleting !== null}
        onOpenChange={(open) => { if (!open) setDeleting(null) }}
        title={t('notify.deleteNamed', { name: deleting?.name ?? '' })}
        description={t('notify.deleteHint')}
        actionLabel={t('common.delete')}
        onConfirm={async () => { if (deleting) await deleteChannel(deleting.id) }}
        success={t('notify.deleted')}
        onDone={refresh}
      />
    </section>
  )
}
