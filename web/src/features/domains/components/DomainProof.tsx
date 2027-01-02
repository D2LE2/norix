import { useCallback, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import '../../../shared/i18n/domain-proof'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState } from '../../../shared/ui/States'
import { sessionStore } from '../../auth/services/session'
import { opsFetch } from '../../ops/services/ops-api'
import { Copyable, CopyButton, Fact } from './parts'

const RECORD = 'TXT'
type Setting = { enabled: boolean }

/** Whether a new domain waits for a code in its DNS (#829). Only the owner changes it. */
export function DomainProofSetting() {
  const { t, apiError } = useLocale()
  const [enabled, setEnabled] = useState<boolean | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const refresh = useCallback(async () => {
    try {
      setEnabled((await opsFetch<Setting>('/domain-proof')).enabled)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, 60_000)

  async function change() {
    setBusy(true)
    try {
      setEnabled((await opsFetch<Setting>('/domain-proof', { method: 'PUT', body: JSON.stringify({ enabled: !enabled }) })).enabled)
    } catch (cause) {
      toast.error(apiError(cause))
    }
    setBusy(false)
  }

  if (error) return <ErrorState what={t('proof.title')} message={error} onRetry={() => void refresh()} />
  if (enabled === null) return null
  return (
    <LayerCard title={t('proof.title')}>
      <div className="flex flex-wrap items-center justify-between gap-4 text-sm">
        <div className="min-w-0 flex-1 basis-64">
          <p>{t(enabled ? 'proof.on' : 'proof.off')}</p>
          {enabled ? null : <p className="text-fg-dim">{t('proof.offHint')}</p>}
        </div>
        {sessionStore.getUser()?.role === Role.OWNER ? <Button type="button" variant="outline" disabled={busy} onClick={() => void change()}>{t(enabled ? 'proof.turnOff' : 'proof.turnOn')}</Button> : null}
      </div>
    </LayerCard>
  )
}

/** The TXT record with the code. */
export function ProofRecord({ name, value }: { name: string; value: string }) {
  const { t } = useLocale()
  return (
    <div className="flex flex-col items-start gap-4">
      <dl className="grid w-full gap-4 text-sm sm:grid-cols-2">
        <Fact name={t('domains.record.type')}>{RECORD}</Fact>
        <Fact name={t('ui.name')}><Copyable text={name} label={t('domains.record.copyName')} /></Fact>
        <Fact name={t('domains.record.value')} wide><code className="nx-mono">{value}</code></Fact>
      </dl>
      <CopyButton text={value} label={t('proof.copyCode')} />
    </div>
  )
}

/** What the last look at the DNS said. */
export function ProofAnswer({ unknown }: { unknown: boolean }) {
  const { t } = useLocale()
  return <p role="status" className="text-sm text-fg-dim">{t(unknown ? 'proof.unknown' : 'proof.missing')}</p>
}
