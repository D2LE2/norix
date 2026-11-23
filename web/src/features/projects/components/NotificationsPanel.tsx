import { useEffect, useState, type FormEvent } from 'react'
import { Bell, Plus, Trash2 } from 'lucide-react'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { NotificationChannel } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import {
  deleteNotificationChannel,
  listNotificationChannels,
  upsertNotificationChannel,
} from '../services/projects-api'

const KIND_IDS = ['webhook', 'slack', 'discord', 'email'] as const

const TARGET_PLACEHOLDERS: Record<(typeof KIND_IDS)[number], string> = {
  webhook: 'https://hooks.example.com/norix',
  slack: 'https://hooks.slack.com/services/…',
  discord: 'https://discord.com/api/webhooks/…',
  email: 'ops@example.com',
}

const EVENT_IDS = ['deploy.succeeded', 'deploy.failed', 'node.down'] as const

const SMTP_DOCS_URL =
  'https://github.com/xiron902224/norix/blob/main/docs/user/ops.md#project-notifications'

function maskTargetDisplay(kind: string, hint: string, maskedLabel: string, configuredLabel: string): string {
  if (!hint || hint === 'configured') return configuredLabel
  if (kind === 'email') {
    const at = hint.indexOf('@')
    if (at > 1) return `${hint.slice(0, 1)}${maskedLabel}${hint.slice(at)}`
    return hint
  }
  if (hint.includes('://')) return hint
  return maskedLabel
}

export function NotificationsPanel({ projectId }: { projectId: string }) {
  const { t, apiError } = useLocale()
  const [channels, setChannels] = useState<NotificationChannel[]>([])
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [addOpen, setAddOpen] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<NotificationChannel | null>(null)
  const [name, setName] = useState('')
  const [kind, setKind] = useState<string>('slack')
  const [target, setTarget] = useState('')
  const [events, setEvents] = useState<string[]>(['deploy.failed', 'node.down'])
  const [enabled, setEnabled] = useState(true)

  async function refresh() {
    setError('')
    try {
      const items = await listNotificationChannels(projectId)
      setChannels(items)
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('notify.loadFailed'))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    setLoading(true)
    void refresh()
  }, [projectId])

  function resetForm() {
    setName('')
    setTarget('')
    setKind('slack')
    setEvents(['deploy.failed', 'node.down'])
    setEnabled(true)
  }

  function toggleEvent(eventId: string) {
    setEvents((current) => (
      current.includes(eventId)
        ? current.filter((item) => item !== eventId)
        : [...current, eventId]
    ))
  }

  function eventLabel(eventId: string): string {
    switch (eventId) {
      case 'deploy.succeeded':
        return t('notify.event.deployOk')
      case 'deploy.failed':
        return t('notify.event.deployFail')
      case 'node.down':
        return t('notify.event.nodeDown')
      default:
        return eventId
    }
  }

  function kindLabel(kindId: string): string {
    switch (kindId) {
      case 'webhook':
        return t('notify.kind.webhook')
      case 'slack':
        return t('notify.kind.slack')
      case 'discord':
        return t('notify.kind.discord')
      case 'email':
        return t('notify.kind.email')
      default:
        return kindId
    }
  }

  async function onCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    setNotice('')
    try {
      await upsertNotificationChannel({
        projectId,
        name: name.trim(),
        kind,
        target: target.trim(),
        events,
        enabled,
      })
      resetForm()
      setAddOpen(false)
      setNotice(t('notify.saved'))
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('notify.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  async function onToggleEnabled(channel: NotificationChannel) {
    setBusy(true)
    setError('')
    try {
      await upsertNotificationChannel({
        id: channel.id,
        projectId,
        name: channel.name,
        kind: channel.kind,
        events: [...channel.events],
        enabled: !channel.enabled,
      })
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('notify.updateFailed'))
    } finally {
      setBusy(false)
    }
  }

  async function onDelete(channelId: string) {
    setBusy(true)
    setError('')
    try {
      await deleteNotificationChannel(channelId)
      setDeleteTarget(null)
      setNotice(t('notify.deleted'))
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('notify.deleteFailed'))
    } finally {
      setBusy(false)
    }
  }

  const selectClass =
    'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

  return (
    <Card>
      <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex flex-col gap-1.5">
          <CardTitle className="flex items-center gap-2 text-base">
            <Bell className="size-4" aria-hidden />
            {t('notify.title')}
          </CardTitle>
          <CardDescription>{t('notify.description')}</CardDescription>
          <p className="text-xs text-muted-foreground">
            {t('notify.ssrfNote')}{' '}
            <a
              className="font-medium underline underline-offset-4"
              href={SMTP_DOCS_URL}
              target="_blank"
              rel="noreferrer"
            >
              {t('notify.smtpDocs')}
            </a>
          </p>
        </div>
        <Button type="button" size="sm" onClick={() => setAddOpen(true)}>
          <Plus data-icon="inline-start" />
          {t('notify.addChannel')}
        </Button>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {error ? (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}
        {notice ? (
          <Alert>
            <AlertDescription>{notice}</AlertDescription>
          </Alert>
        ) : null}

        {loading ? (
          <p className="text-sm text-muted-foreground">{t('notify.loading')}</p>
        ) : channels.length === 0 ? (
          <Empty className="border border-dashed py-8">
            <EmptyHeader>
              <EmptyMedia variant="icon"><Bell /></EmptyMedia>
              <EmptyTitle>{t('notify.emptyTitle')}</EmptyTitle>
              <EmptyDescription>{t('notify.emptyDesc')}</EmptyDescription>
            </EmptyHeader>
            <EmptyContent>
              <Button type="button" size="sm" onClick={() => setAddOpen(true)}>
                {t('notify.addChannel')}
              </Button>
            </EmptyContent>
          </Empty>
        ) : (
          <ul className="flex flex-col gap-3">
            {channels.map((channel) => {
              const targetDisplay = maskTargetDisplay(
                channel.kind,
                channel.targetHint || '',
                t('notify.targetMasked'),
                t('common.configured'),
              )
              return (
                <li
                  key={channel.id}
                  className="flex flex-col gap-3 rounded-lg border p-3 sm:flex-row sm:items-center sm:justify-between"
                >
                  <div className="flex min-w-0 flex-col gap-1">
                    <strong className="text-sm">{channel.name}</strong>
                    <span className="text-xs text-muted-foreground">
                      {kindLabel(channel.kind)} · <span className="font-mono">{targetDisplay}</span>
                      {!channel.enabled ? ` · ${t('common.disabledLabel')}` : ''}
                    </span>
                    <span className="text-xs text-muted-foreground">{channel.events.map(eventLabel).join(', ')}</span>
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <Badge variant={channel.enabled ? 'default' : 'secondary'}>
                      {channel.enabled ? t('common.enabled') : t('common.disabledLabel')}
                    </Badge>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={busy}
                      onClick={() => void onToggleEnabled(channel)}
                    >
                      {channel.enabled ? t('common.disable') : t('common.enable')}
                    </Button>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={busy}
                      aria-label={`${t('notify.deleteChannel')} ${channel.name}`}
                      onClick={() => setDeleteTarget(channel)}
                    >
                      <Trash2 className="size-4" />
                    </Button>
                  </div>
                </li>
              )
            })}
          </ul>
        )}
      </CardContent>

      <Dialog open={addOpen} onOpenChange={(open) => { setAddOpen(open); if (!open) resetForm() }}>
        <DialogContent className="sm:max-w-md">
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreate(event)}>
            <DialogHeader>
              <DialogTitle>{t('notify.addDialogTitle')}</DialogTitle>
              <DialogDescription>{t('notify.addDialogDesc')}</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="notify-name">{t('notify.name')}</FieldLabel>
                <Input
                  id="notify-name"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  placeholder={t('notify.namePlaceholder')}
                  required
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="notify-kind">{t('notify.kind')}</FieldLabel>
                <select
                  id="notify-kind"
                  className={selectClass}
                  value={kind}
                  onChange={(event) => setKind(event.target.value)}
                >
                  {KIND_IDS.map((id) => (
                    <option key={id} value={id}>{kindLabel(id)}</option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="notify-target">
                  {kind === 'email' ? t('notify.targetEmail') : t('notify.targetUrl')}
                </FieldLabel>
                <Input
                  id="notify-target"
                  value={target}
                  onChange={(event) => setTarget(event.target.value)}
                  placeholder={TARGET_PLACEHOLDERS[kind as (typeof KIND_IDS)[number]] ?? ''}
                  required
                  autoComplete="off"
                />
              </Field>
              <fieldset className="flex flex-col gap-2 border-0 p-0">
                <legend className="text-sm font-medium">{t('notify.events')}</legend>
                {EVENT_IDS.map((eventId) => (
                  <label key={eventId} htmlFor={`notify-event-${eventId}`} className="flex items-center gap-2 text-sm">
                    <input
                      id={`notify-event-${eventId}`}
                      type="checkbox"
                      checked={events.includes(eventId)}
                      onChange={() => toggleEvent(eventId)}
                    />
                    {eventLabel(eventId)}
                  </label>
                ))}
              </fieldset>
              <label htmlFor="notify-enabled" className="flex items-center gap-2 text-sm">
                <input
                  id="notify-enabled"
                  type="checkbox"
                  checked={enabled}
                  onChange={(event) => setEnabled(event.target.checked)}
                />
                {t('common.enabled')}
              </label>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setAddOpen(false)} disabled={busy}>
                {t('common.cancel')}
              </Button>
              <Button
                type="submit"
                disabled={busy || !name.trim() || !target.trim() || events.length === 0}
              >
                {busy ? t('common.ellipsis') : t('notify.addChannel')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog open={deleteTarget !== null} onOpenChange={(open) => { if (!open) setDeleteTarget(null) }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('notify.deleteChannel')}</AlertDialogTitle>
            <AlertDialogDescription>
              {deleteTarget ? t('notify.deleteConfirm', { name: deleteTarget.name }) : ''}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={busy}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={busy || !deleteTarget}
              onClick={() => deleteTarget && void onDelete(deleteTarget.id)}
            >
              {t('common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  )
}