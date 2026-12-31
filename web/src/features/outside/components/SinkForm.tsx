import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { addSink } from '../services/outside-api'
import { Options } from './parts'

const PLACES: Record<string, string> = { webhook: 'https://siem.example.com/norix', syslog: 'logs.example.com:6514', s3: 'https://s3.eu-west-1.amazonaws.com' }
const NAMES: Record<string, string> = { webhook: 'siem', syslog: 'siem', s3: 'archive' }
const EXAMPLES = { bucket: 'my-audit', folder: 'norix', key: 'AKIA…' }

export function SinkForm({ onClose, onAdded }: { onClose: () => void; onAdded: (signingKey: string) => void }) {
  const { t, apiError } = useLocale()
  const [kind, setKind] = useState('webhook')
  const [name, setName] = useState('')
  const [address, setAddress] = useState('')
  const [s3, setS3] = useState({ bucket: '', prefix: '', accessKeyId: '', secretAccessKey: '' })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const isS3 = kind === 's3'

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const secret = await addSink(name.trim(), kind, { address: address.trim(), ...(isS3 ? { ...s3, bucket: s3.bucket.trim(), prefix: s3.prefix.trim(), accessKeyId: s3.accessKeyId.trim(), secretAccessKey: s3.secretAccessKey.trim() } : {}) })
      if (!secret) toast.success(t('sinks.added', { name: name.trim() }))
      onAdded(secret)
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }
  const text = (key: 'bucket' | 'prefix' | 'accessKeyId', label: string, placeholder: string, required = true) => (
    <FormField label={label}>
      {(field) => <Input {...field} required={required} autoComplete="off" spellCheck={false} placeholder={placeholder} disabled={busy} value={s3[key]} onChange={(event) => setS3({ ...s3, [key]: event.target.value })} />}
    </FormField>
  )

  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('outside.add')}</DialogTitle>
        <DialogDescription>{t('sinks.addHint')}</DialogDescription>
      </DialogHeader>
      <Options name="kind" title={t('outside.kind')} value={kind} onChange={(value) => { setKind(value); setAddress('') }} disabled={busy} options={[{ value: 'webhook', label: t('outside.kind.webhook') }, { value: 'syslog', label: t('outside.kind.syslog') }, { value: 's3', label: t('outside.kind.s3') }]} />
      <FormField label={t('ui.name')}>
        {(field) => <Input {...field} required maxLength={80} autoComplete="off" placeholder={NAMES[kind]} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      <FormField label={t(kind === 'syslog' ? 'outside.host' : 'outside.address')} help={t(kind === 'syslog' ? 'outside.hostHelp' : 'sinks.httpsHelp')}>
        {(field) => <Input {...field} required type={kind === 'syslog' ? 'text' : 'url'} autoComplete="off" spellCheck={false} placeholder={PLACES[kind]} disabled={busy} value={address} onChange={(event) => setAddress(event.target.value)} />}
      </FormField>
      {isS3 ? (
        <div className="grid gap-4 sm:grid-cols-2">
          {text('bucket', t('sinks.bucket'), EXAMPLES.bucket)}
          {text('prefix', t('sinks.folder'), EXAMPLES.folder, false)}
          {text('accessKeyId', t('sinks.access'), EXAMPLES.key)}
          <FormField label={t('sinks.secret')}>
            {(field) => <PasswordInput {...field} required autoComplete="off" disabled={busy} value={s3.secretAccessKey} onChange={(event) => setS3({ ...s3, secretAccessKey: event.target.value })} />}
          </FormField>
        </div>
      ) : null}
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t(isS3 ? 'sinks.tryGo' : 'sinks.addGo')}</Button>
      </DialogFooter>
    </form>
  )
}
