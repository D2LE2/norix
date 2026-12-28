import { useEffect, useState } from 'react'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { weekday } from '../../databases/lib/backup-schedule'
import { timeIn, writeSchedule, type Every, type Schedule } from '../lib/schedule'
import { getJobTimes } from '../services/jobs-api'

const DAYS = ['1', '2', '3', '4', '5', '6', '0']

/** When a job runs, and always below, the next three times (#482). */
export function ScheduleFields({ value, zone, onChange, disabled }: { value: Schedule; zone: string; onChange: (next: Schedule) => void; disabled?: boolean }) {
  const { t, locale } = useLocale()
  const timed = value.every === 'day' || value.every === 'week'
  return (
    <>
      <FormField label={t('jobs.every')}>
        {(field) => (
          <FormSelect
            id={field.id}
            className="w-full"
            value={value.every}
            disabled={disabled}
            onValueChange={(every) => onChange({ ...value, every: every as Every })}
            options={[
              { value: 'quarter', label: t('jobs.every.quarter') },
              { value: 'hour', label: t('jobs.every.hour') },
              { value: 'day', label: t('jobs.every.day') },
              { value: 'week', label: t('jobs.every.week') },
              { value: 'other', label: t('jobs.every.other') },
            ]}
          />
        )}
      </FormField>
      {timed ? (
        <div className="grid gap-5 sm:grid-cols-2">
          {value.every === 'week' ? (
            <FormField label={t('jobs.day')}>
              {(field) => <FormSelect id={field.id} className="w-full" value={value.day} disabled={disabled} onValueChange={(day) => onChange({ ...value, day })} options={DAYS.map((day) => ({ value: day, label: weekday(day, locale) }))} />}
            </FormField>
          ) : null}
          <FormField label={t('jobs.time')}>
            {(field) => <Input {...field} type="time" required className="dark:[color-scheme:dark]" value={value.time} disabled={disabled} onChange={(event) => onChange({ ...value, time: event.target.value })} />}
          </FormField>
        </div>
      ) : null}
      {value.every === 'other' ? (
        <FormField label={t('jobs.cron')} help={t('jobs.cronHelp')}>
          {(field) => <Input {...field} required className="nx-mono" placeholder="0 9 1 * *" autoComplete="off" spellCheck={false} value={value.cron} disabled={disabled} onChange={(event) => onChange({ ...value, cron: event.target.value })} />}
        </FormField>
      ) : null}
      <NextTimes schedule={writeSchedule(value)} zone={zone} />
    </>
  )
}

function NextTimes({ schedule, zone }: { schedule: string; zone: string }) {
  const { t, locale, apiError } = useLocale()
  const [answer, setAnswer] = useState<{ asked: string; times: string[]; error: string } | null>(null)
  const asked = `${schedule} ${zone}`

  useEffect(() => {
    if (!schedule) return
    let cancelled = false
    // Not at every key of a schedule that is being written.
    const timer = window.setTimeout(() => {
      getJobTimes(schedule, zone).then(
        (times) => { if (!cancelled) setAnswer({ asked, times, error: '' }) },
        (cause) => { if (!cancelled) setAnswer({ asked, times: [], error: apiError(cause) }) },
      )
    }, 300)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [schedule, zone, asked, apiError])

  const ready = schedule && answer?.asked === asked ? answer : null
  return (
    <div className="rounded-lg bg-hover px-4 py-3 text-sm" aria-live="polite">
      <p className="font-[650] text-fg">{t('jobs.next')}</p>
      {!ready ? (
        <p className="text-fg-dim">…</p>
      ) : ready.error ? (
        <p className="text-err [overflow-wrap:anywhere]">{ready.error}</p>
      ) : ready.times.length === 0 ? (
        <p className="text-err">{t('jobs.neverRuns')}</p>
      ) : (
        <ul className="text-fg-dim">
          {ready.times.map((time) => <li key={time}>{timeIn(zone, time, locale)}</li>)}
        </ul>
      )}
      <p className="mt-1 text-fg-faint">{t('jobs.zone', { zone })}</p>
    </div>
  )
}
