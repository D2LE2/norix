import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/textarea'
import type { EgressPolicy } from '../../../gen/v1/agent_pb'
import type { Workload } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { readAddresses } from '../lib/limits'
import { upsertEgressPolicy } from '../services/network-api'

const MODES = [
  { value: 'allow', label: 'network.reach.all', help: 'network.reach.allHelp' },
  { value: 'deny', label: 'network.reach.nothing', help: 'network.reach.nothingHelp' },
  { value: 'allowlist', label: 'network.reach.some', help: 'network.reach.someHelp' },
] as const

export function LimitForm({ app, limit, onClose, onDone }: { app: Workload; limit?: EgressPolicy; onClose: () => void; onDone: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [mode, setMode] = useState(limit?.mode || 'allow')
  const [text, setText] = useState(limit?.allowlist.join('\n') ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [badAddress, setBadAddress] = useState('')

  async function submit(event: FormEvent) {
    event.preventDefault()
    const { list, bad } = readAddresses(text)
    setError('')
    setBadAddress('')
    if (mode === 'allowlist' && (bad || !list.length)) {
      setBadAddress(bad ? t('error.address', { address: bad }) : t('error.noAddress'))
      return
    }
    setBusy(true)
    try {
      await upsertEgressPolicy({ workloadId: app.id, mode, allowlist: mode === 'allowlist' ? list : [] })
      toast.success(t('network.saved'))
      onClose()
      void onDone()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex min-w-0 flex-col gap-5" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('network.formTitle', { name: app.name })}</DialogTitle>
        <DialogDescription>{t('network.formHint')}</DialogDescription>
      </DialogHeader>
      <fieldset className="flex flex-col gap-2" disabled={busy}>
        <legend className="sr-only">{t('network.reach')}</legend>
        {MODES.map((item) => (
          <label key={item.value} className="flex cursor-pointer items-start gap-3 rounded-lg border border-[var(--nx-control-border)] p-3 hover:bg-hover has-checked:border-[var(--nx-brand)] has-focus-visible:outline-2 has-focus-visible:outline-[var(--nx-brand)]">
            <input type="radio" name="reach" value={item.value} checked={mode === item.value} onChange={() => setMode(item.value)} className="mt-0.5 size-4 shrink-0 accent-[var(--nx-brand)]" />
            <span className="text-sm">
              <span className="font-medium text-fg">{t(item.label)}</span>
              <span className="block text-xs text-fg-dim">{t(item.help)}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {mode === 'allowlist' ? (
        <FormField label={t('network.addresses')} help={t('network.addressesHelp')} error={badAddress}>
          {(field) => <Textarea {...field} rows={3} spellCheck={false} autoComplete="off" className="font-mono" placeholder={'203.0.113.10\n198.51.100.0/24'} value={text} onChange={(event) => setText(event.target.value)} />}
        </FormField>
      ) : null}
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('ui.saveChanges')}</Button>
      </DialogFooter>
    </form>
  )
}
