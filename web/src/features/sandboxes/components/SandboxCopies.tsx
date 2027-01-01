import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { Sandbox } from '../../../gen/v1/sandbox_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { getDestination, type Destination } from '../../ops/services/ops-api'
import { onlyFiles } from '../lib/sandbox'
import { copySandbox, forkSandbox } from '../services/sandboxes-api'

const TIMES = ['604800', '2592000', '31536000']
const EXAMPLE = 'ready'
const MOST_FORKS = 10

/** One choice with what it means, or why it cannot be chosen. */
export function Choice({ type = 'checkbox', name, label, note, checked, onChange, disabled }: { type?: 'checkbox' | 'radio'; name?: string; label: string; note?: ReactNode; checked: boolean; onChange: (checked: boolean) => void; disabled?: boolean }) {
  return (
    <label className="flex cursor-pointer items-start gap-3 text-sm has-disabled:cursor-not-allowed">
      <input type={type} name={name} className="mt-1 size-4 shrink-0 accent-[var(--nx-brand)]" checked={checked} disabled={disabled} onChange={(event) => onChange(event.target.checked)} />
      <span className="min-w-0">
        <span className={disabled ? 'text-fg-dim' : ''}>{label}</span>
        {note ? <span className="block text-fg-dim">{note}</span> : null}
      </span>
    </label>
  )
}

/** Sends a form once, and says what went wrong in it. `done` is for one that stays open. */
export function useSend() {
  const { apiError } = useLocale()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function send(action: () => Promise<unknown>) {
    setBusy(true)
    setError('')
    try {
      await action()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }
  return { busy, error, send, done: () => setBusy(false) }
}

export function FormEnd({ busy, error, wait, action, onClose, disabled }: { busy: boolean; error: string; wait: string; action: string; onClose: () => void; disabled?: boolean }) {
  const { t } = useLocale()
  return (
    <>
      {busy ? <p role="status" className="text-sm text-fg-dim">{wait}</p> : null}
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy || disabled}>{action}</Button>
      </DialogFooter>
    </>
  )
}

export const volumeNames = (sandbox: Sandbox) => sandbox.volumes.map((mount) => mount.volume).join(', ')

/** Where Backups keeps things outside of the nodes, or nothing. */
export function useOutside(): string {
  const { t } = useLocale()
  const [place, setPlace] = useState<Destination | null>(null)
  useEffect(() => {
    // Without an answer there is no choice, and the rest of the form works.
    getDestination().then(setPlace, () => undefined)
  }, [])
  if (!place?.source) return ''
  return ['r2', 's3', 'b2'].includes(place.service) ? t(`backups.service.${place.service}` as MessageKey) : t('sandboxes.copy.place')
}

export function CopyForm({ sandbox, onClose }: { sandbox: Sandbox; onClose: () => void }) {
  const { t } = useLocale()
  const { busy, error, send } = useSend()
  const outsidePlace = useOutside()
  const [name, setName] = useState('')
  const [memory, setMemory] = useState(false)
  const [outside, setOutside] = useState(false)
  const [time, setTime] = useState(TIMES[1])
  const why = onlyFiles(sandbox)

  function submit(event: FormEvent) {
    event.preventDefault()
    void send(async () => {
      await copySandbox({ id: sandbox.id, name: name.trim(), memory: memory && !why, outside, ttlSeconds: Number(time) })
      toast.success(t('sandboxes.copy.done', { name: name.trim() }))
      onClose()
    })
  }
  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{t('sandboxes.copy.title', { name: sandbox.name })}</DialogTitle>
        <DialogDescription>{t('sandboxes.copy.hint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('ui.name')}>
        {(field) => <Input {...field} required autoComplete="off" maxLength={100} placeholder={EXAMPLE} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      <div className="flex flex-col gap-4">
        <Choice label={t('sandboxes.copy.memory')} note={why ? t(why) : undefined} checked={memory && !why} onChange={setMemory} disabled={busy || !!why} />
        {outsidePlace ? <Choice label={t('sandboxes.copy.outside', { place: outsidePlace })} checked={outside} onChange={setOutside} disabled={busy} /> : null}
      </div>
      <FormField label={t('sandboxes.copy.ends')}>
        {(field) => <FormSelect id={field.id} className="w-full" value={time} onValueChange={setTime} disabled={busy} options={TIMES.map((value) => ({ value, label: t(`sandboxes.copy.t${value}` as MessageKey) }))} />}
      </FormField>
      {sandbox.volumes.length ? <p className="text-sm text-fg-dim">{t('sandboxes.copy.volume', { name: volumeNames(sandbox) })}</p> : null}
      <FormEnd busy={busy} error={error} wait={t('sandboxes.copy.busy')} action={t('sandboxes.copy')} onClose={onClose} disabled={!name.trim()} />
    </form>
  )
}

export function ForkForm({ sandbox, onClose, onDone }: { sandbox: Sandbox; onClose: () => void; onDone: () => void }) {
  const { t } = useLocale()
  const { busy, error, send } = useSend()
  const why = onlyFiles(sandbox)
  const [count, setCount] = useState('2')
  const [files, setFiles] = useState(!!why)
  const [wrong, setWrong] = useState(false)

  function submit(event: FormEvent) {
    event.preventDefault()
    const n = Number(count)
    const good = Number.isInteger(n) && n >= 1 && n <= MOST_FORKS
    setWrong(!good)
    if (!good) return
    void send(async () => {
      await forkSandbox({ id: sandbox.id, count: n, filesOnly: files || !!why })
      toast.success(n === 1 ? t('sandboxes.fork.done1') : t('sandboxes.fork.done', { n }))
      onDone()
    })
  }
  return (
    <form className="flex min-w-0 flex-col gap-6" noValidate onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{t('sandboxes.fork.title', { name: sandbox.name })}</DialogTitle>
        <DialogDescription>{t('sandboxes.fork.hint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('sandboxes.fork.count')} error={wrong ? t('sandboxes.fork.wrong') : undefined}>
        {(field) => <Input {...field} inputMode="numeric" autoComplete="off" disabled={busy} value={count} onChange={(event) => setCount(event.target.value)} />}
      </FormField>
      <fieldset className="flex flex-col gap-4">
        <legend className="mb-4 text-sm font-medium text-fg-dim">{t('sandboxes.fork.what')}</legend>
        <Choice type="radio" name="fork" label={t('sandboxes.fork.all')} note={why ? t(why) : undefined} checked={!files && !why} onChange={() => setFiles(false)} disabled={busy || !!why} />
        <Choice type="radio" name="fork" label={t('sandboxes.fork.files')} checked={files || !!why} onChange={() => setFiles(true)} disabled={busy} />
      </fieldset>
      <FormEnd busy={busy} error={error} wait={t('sandboxes.fork.busy')} action={t('sandboxes.fork')} onClose={onClose} />
    </form>
  )
}
