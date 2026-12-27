import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { NotificationChannel, Project } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { EVENTS, EVERYTHING, FAILURES, KINDS, whenOf, type When } from '../lib/channels'
import { saveChannel, testChannel } from '../services/notifications-api'

const ALL = 'all'
const CHAT_EXAMPLE = '@alerts'
const MAIL_VARIABLES = ['NORIX_SMTP_ADDR', 'NORIX_SMTP_FROM'].join(', ')

export function ChannelForm({ channel, projects, emailReady, onClose, onDone }: {
  /** Without it, a new one. */
  channel?: NotificationChannel
  projects: Project[]
  emailReady: boolean
  onClose: () => void
  onDone: () => Promise<void>
}) {
  const { t, apiError } = useLocale()
  const [kindId, setKindId] = useState(channel?.kind ?? 'slack')
  const [name, setName] = useState(channel?.name ?? '')
  const [target, setTarget] = useState('')
  const [chat, setChat] = useState('')
  const [when, setWhen] = useState<When>(channel ? whenOf(channel.events) : 'failures')
  const [some, setSome] = useState<string[]>(channel ? [...channel.events] : ['deploy.failed'])
  const [projectId, setProjectId] = useState(channel?.projectId || ALL)
  const [paused, setPaused] = useState(channel ? !channel.enabled : false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const kind = KINDS.find((item) => item.value === kindId) ?? KINDS[0]
  const keeps = channel?.kind === kind.value
  const noMail = kind.value === 'email' && !emailReady
  const telegram = kind.value === 'telegram'
  const events = when === 'failures' ? FAILURES : when === 'everything' ? EVERYTHING : some
  const hasTarget = telegram ? !!target.trim() && !!chat.trim() : !!target.trim()
  const halfTelegram = telegram && !!target.trim() !== !!chat.trim()

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    let saved: NotificationChannel
    try {
      saved = await saveChannel({
        id: channel?.id ?? '',
        projectId: projectId === ALL ? '' : projectId,
        name: name.trim() || t(kind.label),
        kind: kind.value,
        target: hasTarget ? (telegram ? `${target.trim()} ${chat.trim()}` : target.trim()) : '',
        events,
        enabled: !paused,
      })
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
      return
    }
    // A new address is tried at once: the person finds out now, and not when something fails.
    if (hasTarget && !paused) {
      try {
        await testChannel(saved.id)
        toast.success(t('notify.savedTested', { name: saved.name }))
      } catch (cause) {
        toast.error(t('notify.savedNotTested', { reason: apiError(cause) }), { duration: 15_000 })
      }
    } else {
      toast.success(t('notify.saved'))
    }
    onClose()
    void onDone()
  }

  return (
    <form className="flex min-w-0 flex-col gap-5" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{channel ? t('notify.change', { name: channel.name }) : t('notify.add')}</DialogTitle>
        <DialogDescription>{t('notify.formHint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('notify.where')}>
        {(field) => <FormSelect id={field.id} value={kind.value} onValueChange={(value) => { setKindId(value); setTarget('') }} disabled={busy} className="w-full" options={KINDS.map((item) => ({ value: item.value, label: t(item.label) }))} />}
      </FormField>
      {noMail ? (
        <p role="alert" className="rounded-lg bg-err-wash px-3 py-2 text-sm">{t('notify.noMail')} <span className="font-mono text-xs [overflow-wrap:anywhere]">{MAIL_VARIABLES}</span></p>
      ) : (
        <>
          <FormField label={t(kind.field)} help={keeps ? t('notify.keeps') : t(kind.help)}>
            {(field) => (
              <Input
                {...field}
                required={!keeps}
                type={kind.value === 'email' ? 'email' : kind.value === 'telegram' ? 'text' : 'url'}
                autoComplete="off"
                spellCheck={false}
                placeholder={!keeps ? kind.example : telegram ? '••••••' : channel?.targetHint}
                disabled={busy}
                value={target}
                onChange={(event) => setTarget(event.target.value)}
              />
            )}
          </FormField>
          {telegram ? (
            <FormField label={t('notify.chat')} help={t('notify.chatHelp')}>
              {(field) => <Input {...field} required={!keeps || halfTelegram} autoComplete="off" spellCheck={false} placeholder={keeps ? channel?.targetHint : CHAT_EXAMPLE} disabled={busy} value={chat} onChange={(event) => setChat(event.target.value)} />}
            </FormField>
          ) : null}
        </>
      )}
      <FormField label={t('ui.name')} help={t('notify.nameHelp', { name: t(kind.label) })}>
        {(field) => <Input {...field} autoComplete="off" maxLength={80} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      <FormField label={t('notify.when')}>
        {(field) => (
          <FormSelect id={field.id} value={when} onValueChange={(value) => setWhen(value as When)} disabled={busy} className="w-full" options={[
            { value: 'failures', label: t('notify.when.failures') },
            { value: 'everything', label: t('notify.when.everything') },
            { value: 'some', label: t('notify.when.some') },
          ]} />
        )}
      </FormField>
      {when === 'some' ? (
        <fieldset className="flex flex-col gap-2" disabled={busy}>
          <legend className="sr-only">{t('notify.when')}</legend>
          {EVENTS.map((event) => (
            <Check key={event.value} label={t(event.label)} checked={some.includes(event.value)} onChange={(checked) => setSome(checked ? [...some, event.value] : some.filter((item) => item !== event.value))} />
          ))}
        </fieldset>
      ) : null}
      {projects.length > 1 || projectId !== ALL ? (
        <FormField label={t('notify.about')}>
          {(field) => <FormSelect id={field.id} value={projectId} onValueChange={setProjectId} disabled={busy} className="w-full" options={[{ value: ALL, label: t('notify.allProjects') }, ...projects.map((project) => ({ value: project.id, label: project.name }))]} />}
        </FormField>
      ) : null}
      {channel ? <Check label={t('notify.pause')} checked={paused} onChange={setPaused} disabled={busy} /> : null}
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy || noMail || events.length === 0 || (!keeps && !hasTarget) || halfTelegram}>
          {channel ? t('ui.saveChanges') : t('notify.addAndTest')}
        </Button>
      </DialogFooter>
    </form>
  )
}

function Check({ label, checked, onChange, disabled }: { label: string; checked: boolean; onChange: (checked: boolean) => void; disabled?: boolean }) {
  return (
    <label className="flex min-h-6 cursor-pointer items-center gap-2.5 text-sm">
      <input type="checkbox" className="size-4 shrink-0 accent-[var(--nx-brand)]" checked={checked} disabled={disabled} onChange={(event) => onChange(event.target.checked)} />
      {label}
    </label>
  )
}
