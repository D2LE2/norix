import { useState, type FormEvent, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { localTime, parseSchedule, toSchedule, weekday, type BackupPlan } from '../lib/backup-schedule'

/** When the backups are made and how many stay, for a database and for the volumes of an app. */
export function BackupPlanForm({ name, schedule, keep: kept, save: store, onClose, onSaved, children }: {
  name: string
  schedule: string
  keep: number
  /** Can throw what is wrong with `children`. */
  save: (schedule: string, keep: number) => Promise<unknown>
  onClose: () => void
  onSaved: () => Promise<void>
  children?: ReactNode
}) {
  const { t, locale, apiError } = useLocale()
  const saved = parseSchedule(schedule)
  const [plan, setPlan] = useState<BackupPlan>(saved)
  const [keep, setKeep] = useState(String(kept || 7))
  const [errors, setErrors] = useState<{ time?: string; keep?: string; save?: string }>({})
  const [saving, setSaving] = useState(false)
  const timed = plan.every === 'day' || plan.every === 'week'
  const on = plan.every !== 'off'

  async function save(event: FormEvent) {
    event.preventDefault()
    const count = Number(keep)
    const found = {
      time: timed && !plan.time ? t('databases.plan.timeError') : undefined,
      keep: on && !(Number.isInteger(count) && count >= 1 && count <= 100) ? t('databases.plan.keepError') : undefined,
    }
    setErrors(found)
    if (found.time || found.keep) return
    setSaving(true)
    try {
      await store(toSchedule(plan), on ? count : 0)
    } catch (cause) {
      setErrors({ save: apiError(cause) })
      setSaving(false)
      return
    }
    toast.success(t(on ? 'databases.plan.saved' : 'databases.plan.removed'))
    await onSaved().catch((cause) => toast.error(apiError(cause)))
  }

  return (
    <form className="flex flex-col gap-4" noValidate onSubmit={(event) => void save(event)}>
      <DialogHeader>
        <DialogTitle>{t('databases.plan.title', { name })}</DialogTitle>
        <DialogDescription>{t('databases.plan.body')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('databases.plan.when')}>
        {(field) => (
          <FormSelect
            id={field.id}
            className="w-full"
            value={plan.every}
            onValueChange={(every) => setPlan({ ...plan, every: every as BackupPlan['every'] })}
            options={[
              { value: 'off', label: t('databases.plan.off') },
              { value: 'hour', label: t('databases.plan.hour') },
              { value: 'day', label: t('databases.plan.day') },
              { value: 'week', label: t('databases.plan.week') },
              ...(saved.every === 'custom' ? [{ value: 'custom', label: t('databases.plan.custom', { cron: saved.cron }) }] : []),
            ]}
          />
        )}
      </FormField>
      {plan.every === 'week' ? (
        <FormField label={t('databases.plan.weekday')}>
          {(field) => (
            <FormSelect
              id={field.id}
              className="w-full"
              value={plan.day}
              onValueChange={(day) => setPlan({ ...plan, day })}
              options={['1', '2', '3', '4', '5', '6', '0'].map((day) => ({ value: day, label: weekday(day, locale) }))}
            />
          )}
        </FormField>
      ) : null}
      {timed ? (
        <FormField
          label={t('databases.plan.time')}
          error={errors.time}
          help={plan.time ? t('databases.plan.localTime', { time: localTime(plan.time, locale) }) : undefined}
        >
          {(field) => <Input {...field} type="time" className="dark:[color-scheme:dark]" value={plan.time} onChange={(event) => setPlan({ ...plan, time: event.target.value })} />}
        </FormField>
      ) : null}
      {on ? (
        <FormField label={t('databases.plan.keep')} error={errors.keep} help={t('databases.plan.keepHelp')}>
          {(field) => <Input {...field} inputMode="numeric" value={keep} onChange={(event) => setKeep(event.target.value)} />}
        </FormField>
      ) : null}
      {on ? children : null}
      {errors.save ? (
        <p role="alert" className="text-sm text-destructive">
          {errors.save}
        </p>
      ) : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={saving} onClick={onClose}>
          {t('ui.cancel')}
        </Button>
        <Button type="submit" disabled={saving}>
          {t('databases.plan.save')}
        </Button>
      </DialogFooter>
    </form>
  )
}
