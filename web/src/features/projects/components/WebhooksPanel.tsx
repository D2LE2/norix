import { useEffect, useState } from 'react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { CopyButton } from '../../../shared/ui/CopyButton'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { createWebhook, listWebhooks, revokeWebhook, type PushWebhook } from '../services/webhooks-api'

/** With `connected`, the app deploys by its connected account: only the webhooks that still work are here, to remove them. */
export function WebhooksPanel({ workloadId, branch, connected = false }: { workloadId: string; branch: string; connected?: boolean }) {
  const { t, apiError, locale } = useLocale()
  const [items, setItems] = useState<PushWebhook[] | null>(null)
  const [created, setCreated] = useState<{ url: string; secret: string } | null>(null)
  const [revokeId, setRevokeId] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function refresh() {
    setItems(await listWebhooks(workloadId))
  }

  useEffect(() => {
    let cancelled = false
    listWebhooks(workloadId).then(
      (loaded) => { if (!cancelled) setItems(loaded) },
      (cause) => { if (!cancelled) setError(apiError(cause)) },
    )
    return () => { cancelled = true }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- load once per application
  }, [workloadId])

  async function onCreate() {
    setBusy(true)
    setError('')
    try {
      setCreated(await createWebhook(workloadId))
      await refresh()
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  const date = (value: string) => new Date(value).toLocaleString(locale)

  if (connected && !items?.length && !error) return null

  return (
    <LayerCard
      title={t(connected ? 'application.webhook.oldTitle' : 'application.webhook.title')}
      description={t(connected ? 'application.webhook.oldDescription' : 'application.webhook.description', { branch })}
      actions={connected ? undefined : <Button type="button" variant="outline" disabled={busy} onClick={() => void onCreate()}>{t('application.webhook.create')}</Button>}
    >
      <div className="flex flex-col gap-4">
        {error ? <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert> : null}
        {created ? (
          <Alert>
            <AlertDescription className="flex flex-col gap-2">
              <span className="font-medium">{t('application.webhook.copyNow')}</span>
              {([['url', created.url], ['secret', created.secret]] as const).map(([key, value]) => (
                <span key={key} className="flex flex-wrap items-center gap-2">
                  {t(`application.webhook.${key}`)}
                  <code className="nx-mono break-all" data-testid={`webhook-${key}`}>{value}</code>
                  <CopyButton value={value} />
                </span>
              ))}
              <span>{t('application.webhook.github')}</span>
            </AlertDescription>
          </Alert>
        ) : null}
        {items?.length === 0 ? <p className="text-sm text-fg-dim">{t('application.webhook.empty')}</p> : null}
        {items?.map((item) => (
          <div key={item.id} className="flex flex-wrap items-center justify-between gap-2 text-sm">
            <div className="flex max-w-prose flex-col gap-1">
              <span>
                {t('application.webhook.created', { date: date(item.created_at) })}
                {' · '}
                {item.last_used_at
                  ? t('application.webhook.lastUsed', { date: date(item.last_used_at) })
                  : t('application.webhook.neverUsed')}
                {item.legacy ? <Badge variant="destructive" className="ml-2">{t('application.webhook.legacy')}</Badge> : null}
              </span>
              {item.legacy ? <span className="text-fg-dim">{t('application.webhook.legacyHelp')}</span> : null}
            </div>
            <Button type="button" variant="outline" size="sm" onClick={() => setRevokeId(item.id)}>
              {t('application.webhook.revoke')}
            </Button>
          </div>
        ))}
      </div>
      <ConfirmDestructiveDialog
        open={revokeId !== ''}
        onOpenChange={(open) => { if (!open) setRevokeId('') }}
        title={t('application.webhook.revokeTitle')}
        description={t('application.webhook.revokeBody')}
        actionLabel={t('application.webhook.revoke')}
        onConfirm={() => revokeWebhook(workloadId, revokeId)}
        success={t('application.webhook.revoked')}
        onDone={refresh}
      />
    </LayerCard>
  )
}
