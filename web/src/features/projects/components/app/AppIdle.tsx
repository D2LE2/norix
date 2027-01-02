import { useState, type FormEvent, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Role } from '../../../../gen/v1/auth_pb'
import type { Workload } from '../../../../gen/v1/workload_pb'
import '../../../../shared/i18n/idle'
import { useLocale } from '../../../../shared/i18n'
import { changes } from '../../../../shared/lib/changes'
import { relativeAge } from '../../../../shared/lib/format'
import { FormSelect } from '../../../../shared/ui/FormSelect'
import { LayerCard } from '../../../../shared/ui/LayerCard'
import { sessionStore } from '../../../auth/services/session'
import { at, IDLE_TIMES, idleTime } from '../../lib/idle'
import { setWorkloadIdle, wakeWorkload } from '../../services/projects-api'
import { Part } from './parts'

export function useMayChange() {
  const role = sessionStore.getUser()?.role
  return role === Role.OWNER || role === Role.ADMIN
}

/** Starts an app that sleeps, as a visit does. The page sees it in its next look. */
export function WakeButton({ app, label }: { app: Workload; label?: string }) {
  const { t, apiError } = useLocale()
  const [busy, setBusy] = useState(false)
  async function wake() {
    setBusy(true)
    try {
      await wakeWorkload(app.id)
      toast.success(t('idle.wakingNow', { name: app.name }))
      changes.emit()
    } catch (cause) {
      toast.error(apiError(cause))
    } finally {
      setBusy(false)
    }
  }
  return useMayChange() ? <Button type="button" variant="outline" disabled={busy} onClick={() => void wake()}>{label ?? t('idle.wake')}</Button> : null
}

/** In the settings: what happens when nobody visits the app (#360). */
export function IdleSettings({ app, base }: { app: Workload; base: string }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const mayChange = useMayChange()
  const now = app.idle?.seconds ?? 0
  const [sleeps, setSleeps] = useState(now > 0)
  const [time, setTime] = useState(now || 900)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const blocked = app.idle?.blocked
  const place = app.placements.find((item) => item.index === 0)
  const times = [...new Set([...IDLE_TIMES, time])].sort((a, b) => a - b)

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      await setWorkloadIdle(app.id, sleeps ? time : 0)
      toast.success(sleeps ? t('idle.savedOn', { name: app.name, time: idleTime(t, time) }) : t('idle.savedOff', { name: app.name }))
      changes.emit()
      navigate(base)
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  let body: ReactNode
  if (blocked) {
    const why: Record<string, ReactNode> = {
      volume: <>{t('idle.why.volume')} <Link className="underline underline-offset-4" to={`${base}/volumes`}>{t('idle.seeVolume')}</Link></>,
      replicas: t('idle.why.replicas', { n: app.replicaCount }),
      compose: t('idle.why.compose'),
      node: <>{t('idle.why.node', { name: place?.nodeName ?? '' })} <Link className="underline underline-offset-4" to={`/nodes/${app.assignedNodeId}`}>{t('idle.seeNode', { name: place?.nodeName ?? '' })}</Link></>,
    }
    body = (
      <div className="max-w-[70ch] text-sm">
        <p className="font-medium text-fg">{t('idle.cannot')}</p>
        <p className="mt-1 text-fg-dim">{why[blocked] ?? t('idle.why.runtime')}</p>
      </div>
    )
  } else if (!mayChange) {
    body = <p className="text-sm text-fg-dim">{now ? t('idle.stopsAfter', { time: idleTime(t, now) }) : t('idle.always')}</p>
  } else {
    const option = (value: boolean, label: string, note: string) => (
      <label className="flex cursor-pointer items-start gap-3 text-sm">
        <input type="radio" name="idle" className="mt-1 size-4 shrink-0 accent-[var(--nx-brand)]" checked={sleeps === value} disabled={busy} onChange={() => setSleeps(value)} />
        <span className="min-w-0">
          <span className="font-medium text-fg">{label}</span>
          <span className="block text-fg-dim">{note}</span>
        </span>
      </label>
    )
    body = (
      <form className="max-w-3xl" onSubmit={(event) => void onSubmit(event)}>
        <fieldset className="grid gap-4">
          <legend className="sr-only">{t('idle.title')}</legend>
          {option(false, t('idle.always'), t('idle.alwaysHint'))}
          {option(true, t('idle.sleeps'), t('idle.sleepsHint', { memory: String(app.memoryLimitMb) }))}
        </fieldset>
        {sleeps ? (
          <div className="mt-6 grid gap-4">
            <Field className="max-w-xs">
              <FieldLabel htmlFor="idle-time">{t('idle.after')}</FieldLabel>
              <FormSelect id="idle-time" value={String(time)} onValueChange={(value) => setTime(Number(value))} options={times.map((value) => ({ value: String(value), label: idleTime(t, value) }))} />
            </Field>
            <p className="max-w-[70ch] text-sm text-fg-dim">{t('idle.afterHint')}</p>
            <p className="max-w-[70ch] text-sm text-fg">{t('idle.careful')}</p>
          </div>
        ) : null}
        {error ? <p role="alert" className="mt-4 text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
        <Button type="submit" size="lg" variant="outline" className="mt-6" disabled={busy}>{t('idle.save')}</Button>
      </form>
    )
  }
  return <LayerCard title={t('idle.title')}>{body}</LayerCard>
}

/** In the summary of an app that has the option. */
export function IdleSummary({ app, base }: { app: Workload; base: string }) {
  const { t } = useLocale()
  const mayChange = useMayChange()
  const idle = app.idle
  if (!idle?.seconds) return null
  const facts = [
    [t('idle.lastVisit'), relativeAge(t, at(idle.lastVisitAt))],
    [t('idle.stops'), idleTime(t, idle.seconds)],
    [t('idle.wakes'), String(idle.wakesToday)],
    [t('idle.took'), idle.lastWakeMs ? t('idle.tookSeconds', { n: (Number(idle.lastWakeMs) / 1000).toFixed(1) }) : '—'],
  ]
  return (
    <Part title={t('idle.noVisits')}>
      <div className="nx-card">
        <div className="nx-well">
          <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-4">
            {facts.map(([name, value]) => (
              <div key={name}>
                <dt className="text-fg-dim">{name}</dt>
                <dd className="mt-1 font-medium text-fg">{value}</dd>
              </div>
            ))}
          </dl>
          {mayChange ? (
            <div className="mt-6 flex flex-wrap gap-2">
              {idle.state === 'asleep' ? <WakeButton app={app} /> : null}
              <Button asChild variant="outline"><Link to={`${base}/configuration`}>{t('idle.change')}</Link></Button>
            </div>
          ) : null}
        </div>
      </div>
    </Part>
  )
}

/** What the state means, where the person looks first. */
export function IdleState({ app, base }: { app: Workload; base: string }) {
  const { t, apiError } = useLocale()
  const missing = /variable|environment/i.test(app.lastError)
  if (app.status === 'failed') {
    return (
      <section role="alert" className="rounded-2xl bg-err-wash p-(--nx-pad)">
        <h2 className="nx-card-title">{t('idle.notRunning')}</h2>
        <p className="mt-2 text-sm [overflow-wrap:anywhere]">{apiError(app.lastError)}</p>
        <p className="mt-2 text-sm">{t('idle.visitorSees')}</p>
        <div className="mt-4 flex flex-wrap gap-2">
          {missing ? <Button asChild variant="outline"><Link to={`${base}/environment-variables`}>{t('idle.seeVariables')}</Link></Button> : null}
          <WakeButton app={app} label={t('idle.again')} />
          <Button asChild variant="outline"><Link to={`${base}/logs`}>{t('idle.seeLogs')}</Link></Button>
        </div>
      </section>
    )
  }
  const text = app.status === 'asleep' ? 'idle.asleep' : app.status === 'waking' ? 'idle.waking' : 'idle.stopped'
  return <p role="status" className="text-sm text-fg">{t(text)}</p>
}

/** The terminal is inside of the app, and opening it does not wake the app. */
export function IdleTerminal({ app }: { app: Workload }) {
  const { t } = useLocale()
  return (
    <div className="text-sm">
      <p className="font-medium text-fg">{t('idle.off')}</p>
      <p className="mt-1 mb-4 max-w-[70ch] text-fg-dim">{t('idle.terminal')}</p>
      <WakeButton app={app} />
    </div>
  )
}
