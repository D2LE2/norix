import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Loader2Icon } from 'lucide-react'
import { useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { checkDestination, getDestination, saveDestination, type Destination } from '../services/ops-api'

const SERVICES: Record<string, { label: MessageKey; address: string }> = {
  r2: { label: 'backups.service.r2', address: 'https://<id>.r2.cloudflarestorage.com' },
  s3: { label: 'backups.service.s3', address: 'https://s3.eu-west-1.amazonaws.com' },
  b2: { label: 'backups.service.b2', address: 'https://s3.eu-central-003.backblazeb2.com' },
  other: { label: 'backups.service.other', address: 'https://s3.example.com' },
}

/** Where all the backups go, besides the server that makes them (#484). */
export function DestinationCard({ canChange, onChanged }: { canChange: boolean; onChanged: (destination: Destination) => void }) {
  const { t, apiError } = useLocale()
  const [query, setQuery] = useSearchParams()
  const [destination, setDestination] = useState<Destination | null>(null)
  const [error, setError] = useState('')
  const [checking, setChecking] = useState(false)
  const [problem, setProblem] = useState('')
  const open = canChange && !!destination && query.has('destination')
  const setOpen = (next: boolean) => setQuery(next ? { destination: '1' } : {}, { replace: true })

  const show = useCallback((next: Destination) => {
    setDestination(next)
    setProblem(next.problem ? apiError(next.problem) : '')
    onChanged(next)
  }, [apiError, onChanged])
  const load = useCallback(() => {
    getDestination().then((next) => {
      show(next)
      setError('')
    }, (cause) => setError(apiError(cause)))
  }, [show, apiError])
  useEffect(load, [load])

  async function check() {
    setChecking(true)
    try {
      await checkDestination()
      setProblem('')
      toast.success(t('backups.checked'))
    } catch (cause) {
      setProblem(apiError(cause))
    }
    setChecking(false)
  }

  const service = destination && SERVICES[destination.service]
  return (
    <LayerCard title={t('backups.where')} description={t('backups.whereHint')}>
      {error ? <ErrorState what={t('backups.where')} message={error} onRetry={load} /> : null}
      {!destination ? (
        error ? null : <LoadingRows rows={1} />
      ) : (
        <div className="flex flex-col gap-4 text-sm">
          {destination.source ? (
            <dl className="grid gap-x-8 gap-y-4 sm:grid-cols-3">
              {[
                [t('backups.service'), service ? t(service.label) : t('backups.service.other')],
                [t('backups.bucket'), destination.bucket || '—'],
                [t('backups.address'), destination.endpoint || '—'],
              ].map(([name, value]) => (
                <div key={name} className="min-w-0">
                  <dt className="text-fg-dim">{name}</dt>
                  <dd className="[overflow-wrap:anywhere]">{value}</dd>
                </div>
              ))}
            </dl>
          ) : (
            <p>{t('backups.onlyInside')}</p>
          )}
          {destination.source === 'settings' ? <p className="text-fg-dim">{t('backups.fromSettings')}</p> : null}
          {problem ? <p role="alert" className="rounded-lg bg-err-wash px-4 py-3 [overflow-wrap:anywhere]"><strong className="block font-[650]">{t('backups.broken')}</strong>{problem}</p> : null}
          {canChange ? (
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant={destination.source ? 'outline' : 'default'} onClick={() => setOpen(true)}>{t(destination.source ? 'backups.change' : 'backups.outside')}</Button>
              {destination.source ? (
                <Button type="button" variant="outline" disabled={checking} onClick={() => void check()}>
                  {checking ? <Loader2Icon data-icon="inline-start" className="animate-spin" aria-hidden /> : null}
                  {t(checking ? 'backups.checking' : 'backups.check')}
                </Button>
              ) : null}
            </div>
          ) : null}
        </div>
      )}
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          {open ? <DestinationForm destination={destination} onClose={() => setOpen(false)} onSaved={(next) => { setOpen(false); show(next) }} /> : null}
        </DialogContent>
      </Dialog>
    </LayerCard>
  )
}

function DestinationForm({ destination, onClose, onSaved }: { destination: Destination; onClose: () => void; onSaved: (next: Destination) => void }) {
  const { t, apiError } = useLocale()
  const own = destination.source === 'panel'
  const [service, setService] = useState(own ? destination.service : 'r2')
  const [bucket, setBucket] = useState(own ? destination.bucket : '')
  const [endpoint, setEndpoint] = useState(own ? destination.endpoint : '')
  const [keyId, setKeyId] = useState(own ? destination.access_key_id : '')
  const [secret, setSecret] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [empty, setEmpty] = useState(false)
  const keeps = own && keyId.trim() === destination.access_key_id
  const missing = (value: string) => (empty && !value.trim() ? t('backups.missing') : undefined)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setError('')
    const wrong = ![bucket, endpoint, keyId].every((value) => value.trim()) || !(secret.trim() || keeps)
    setEmpty(wrong)
    if (wrong) return
    setBusy(true)
    try {
      const saved = await saveDestination({ service, bucket, endpoint, access_key_id: keyId, secret_key: secret })
      toast.success(t('backups.savedPlace'))
      onSaved(saved)
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex min-w-0 flex-col gap-4" noValidate autoComplete="off" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('backups.where')}</DialogTitle>
        <DialogDescription>{t('backups.formHint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('backups.service')}>
        {(field) => (
          <FormSelect id={field.id} className="w-full" value={service} onValueChange={setService} options={Object.entries(SERVICES).map(([value, item]) => ({ value, label: t(item.label) }))} />
        )}
      </FormField>
      <FormField label={t('backups.bucket')} help={t('backups.bucketHelp')} error={missing(bucket)}>
        {(field) => <Input {...field} spellCheck={false} value={bucket} onChange={(event) => setBucket(event.target.value)} />}
      </FormField>
      <FormField label={t('backups.address')} help={t('backups.addressHelp')} error={missing(endpoint)}>
        {(field) => <Input {...field} type="url" spellCheck={false} placeholder={SERVICES[service]?.address} value={endpoint} onChange={(event) => setEndpoint(event.target.value)} />}
      </FormField>
      <FormField label={t('backups.keyId')} error={missing(keyId)}>
        {(field) => <Input {...field} spellCheck={false} value={keyId} onChange={(event) => setKeyId(event.target.value)} />}
      </FormField>
      <FormField label={t('backups.secret')} help={t(keeps ? 'backups.secretKeep' : 'backups.secretHelp')} error={keeps ? undefined : missing(secret)}>
        {(field) => <Input {...field} type="password" autoComplete="new-password" value={secret} onChange={(event) => setSecret(event.target.value)} />}
      </FormField>
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>
          {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" aria-hidden /> : null}
          {t(busy ? 'backups.checking' : 'backups.checkAndSave')}
        </Button>
      </DialogFooter>
    </form>
  )
}
