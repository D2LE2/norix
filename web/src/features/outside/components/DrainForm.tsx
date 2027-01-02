import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { DATA } from '../lib/drain'
import { addDrain, type Place } from '../services/outside-api'
import { Options } from './parts'

const ALL = 'all'

export function DrainForm({ places, onClose, onAdded }: { places: Place[]; onClose: () => void; onAdded: (signingKey: string) => void }) {
  const { t, apiError } = useLocale()
  const [kind, setKind] = useState('otlp')
  const [name, setName] = useState('')
  const [address, setAddress] = useState('')
  const [header, setHeader] = useState('Authorization')
  const [key, setKey] = useState('')
  const [scope, setScope] = useState(ALL)
  const [what, setWhat] = useState({ logs: true, metrics: false, traces: false, sandboxes: false, sandboxTraces: false })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const otlp = kind === 'otlp'
  const [projectId = '', workloadId = ''] = scope === ALL ? [] : scope.split('/')
  // The sandboxes are not of an app.
  const can = { logs: true, metrics: otlp, traces: otlp, sandboxes: !workloadId, sandboxTraces: otlp && !workloadId }
  const sends = { logs: what.logs, metrics: otlp && what.metrics, traces: otlp && what.traces && !!projectId, sandboxes: what.sandboxes && !workloadId, sandboxTraces: otlp && what.sandboxTraces && !workloadId }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!Object.values(sends).some(Boolean)) return setError(t('drains.chooseOne'))
    setBusy(true)
    setError('')
    try {
      const secret = await addDrain({ name: name.trim(), kind, projectId, workloadId, ...sends }, address.trim(), otlp && key.trim() ? { [header.trim()]: key.trim() } : {})
      if (!secret) toast.success(t('drains.added', { name: name.trim() }))
      onAdded(secret)
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('outside.add')}</DialogTitle>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Options name="kind" title={t('outside.kind')} value={kind} onChange={(value) => { setKind(value); setAddress('') }} disabled={busy} options={[{ value: 'otlp', label: t('outside.kind.otlp') }, { value: 'syslog', label: t('outside.kind.syslog') }, { value: 'http', label: t('outside.kind.http') }]} />
        {kind !== 'syslog' ? <p className="text-xs text-fg-dim">{t(otlp ? 'drains.otlpHint' : 'drains.httpHint')}</p> : null}
      </div>
      <FormField label={t('ui.name')}>
        {(field) => <Input {...field} required maxLength={80} autoComplete="off" placeholder={NAMES[kind]} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      <FormField label={t(kind === 'syslog' ? 'outside.host' : 'outside.address')} help={kind === 'syslog' ? t('outside.hostHelp') : undefined}>
        {(field) => <Input {...field} required type={kind === 'syslog' ? 'text' : 'url'} autoComplete="off" spellCheck={false} placeholder={PLACES[kind]} disabled={busy} value={address} onChange={(event) => setAddress(event.target.value)} />}
      </FormField>
      {otlp ? (
        <div className="grid gap-4 sm:grid-cols-2">
          <FormField label={t('drains.header')}>
            {(field) => <Input {...field} required={!!key.trim()} autoComplete="off" spellCheck={false} disabled={busy} value={header} onChange={(event) => setHeader(event.target.value)} />}
          </FormField>
          <FormField label={t('drains.key')} help={t('drains.keyHelp')}>
            {(field) => <PasswordInput {...field} autoComplete="off" disabled={busy} value={key} onChange={(event) => setKey(event.target.value)} />}
          </FormField>
        </div>
      ) : null}
      <FormField label={t('drains.which')}>
        {(field) => (
          <FormSelect id={field.id} className="w-full" value={scope} onValueChange={setScope} disabled={busy} options={[
            { value: ALL, label: t('drains.all') },
            ...places.flatMap((place) => [
              { value: place.projectId, label: t('drains.ofProject', { name: place.projectName }) },
              ...place.apps.map((app) => ({ value: `${place.projectId}/${app.id}`, label: `${app.name} (${place.projectName})` })),
            ]),
          ]} />
        )}
      </FormField>
      <fieldset className="flex flex-col gap-2" disabled={busy}>
        <legend className="mb-2 text-sm font-medium text-fg-dim">{t('drains.what')}</legend>
        {DATA.filter((item) => can[item]).map((item) => (
          <label key={item} className="flex min-h-6 items-center gap-2 text-sm has-disabled:text-fg-faint">
            <input type="checkbox" className="size-4 shrink-0 accent-[var(--nx-brand)]" checked={sends[item]} disabled={item === 'traces' && !projectId} onChange={(event) => setWhat({ ...what, [item]: event.target.checked })} />
            {t(`drains.${item}`)}
          </label>
        ))}
        {otlp && (!projectId || sends.traces) ? <p className="text-xs text-fg-dim">{t(projectId ? 'drains.tracesHint' : 'drains.tracesNeed')}</p> : null}
      </fieldset>
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('ui.add')}</Button>
      </DialogFooter>
    </form>
  )
}

const NAMES: Record<string, string> = { otlp: 'grafana', syslog: 'siem', http: 'archive' }
const PLACES: Record<string, string> = { otlp: 'https://otlp.example.com', syslog: 'logs.example.com:6514', http: 'https://logs.example.com/norix' }
