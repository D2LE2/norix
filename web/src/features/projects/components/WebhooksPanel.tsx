import { useEffect, useState } from 'react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { CopyButton } from '../../../shared/ui/CopyButton'
import { createWebhook, listWebhooks, revokeWebhook, type PushWebhook } from '../services/webhooks-api'

export function WebhooksPanel({ workloadId, branch }: { workloadId: string; branch: string }) {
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

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-start justify-between gap-2">
        <div className="flex flex-col gap-1.5">
          <CardTitle>{t('application.webhook.title')}</CardTitle>
          <CardDescription>{t('application.webhook.description', { branch })}</CardDescription>
        </div>
        <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => void onCreate()}>
          {t('application.webhook.create')}
        </Button>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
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
        {items?.length === 0 ? <p className="text-sm text-muted-foreground">{t('application.webhook.empty')}</p> : null}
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
              {item.legacy ? <span className="text-muted-foreground">{t('application.webhook.legacyHelp')}</span> : null}
            </div>
            <Button type="button" variant="outline" size="sm" onClick={() => setRevokeId(item.id)}>
              {t('application.webhook.revoke')}
            </Button>
          </div>
        ))}
      </CardContent>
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
    </Card>
  )
}
