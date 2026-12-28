import { useEffect, useState } from 'react'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import type { Job } from '../../../gen/v1/job_pb'
import type { Workload } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { listWorkloads } from '../../projects/services/projects-api'
import { hereZone, readSchedule, writeSchedule } from '../lib/schedule'
import type { JobInput } from '../services/jobs-api'

const OTHER_IMAGE = 'image'

/** What the form of a job has, for a new one and for the settings. */
export function useJobDraft(job?: Job) {
  const [uses, setUses] = useState(job ? job.workloadId || OTHER_IMAGE : '')
  const [image, setImage] = useState(job?.image ?? '')
  const [command, setCommand] = useState(job?.command ?? '')
  const [schedule, setSchedule] = useState(() => readSchedule(job?.schedule ?? ''))
  const [name, setName] = useState(job?.name ?? '')
  const [policy, setPolicy] = useState(job?.concurrencyPolicy || 'forbid')
  const [retries, setRetries] = useState(String(job?.maxRetries ?? 0))
  const [minutes, setMinutes] = useState(String((job?.timeoutSeconds || 3600) / 60))
  const zone = job?.timeZone || hereZone()
  const input: JobInput = {
    name: name.trim(),
    workloadId: uses === OTHER_IMAGE ? '' : uses,
    image: uses === OTHER_IMAGE ? image.trim() : '',
    command: command.trim(),
    schedule: writeSchedule(schedule),
    timeZone: zone,
    concurrencyPolicy: policy,
    maxRetries: Number(retries),
    timeoutSeconds: Math.round(Number(minutes) * 60),
  }
  return { uses, setUses, image, setImage, command, setCommand, schedule, setSchedule, name, setName, policy, setPolicy, retries, setRetries, minutes, setMinutes, zone, input }
}

export type JobDraft = ReturnType<typeof useJobDraft>

/** What it runs: an app of the environment, or another image. */
export function WhatFields({ draft, projectId, environmentId, disabled }: { draft: JobDraft; projectId: string; environmentId: string; disabled?: boolean }) {
  const { t, apiError } = useLocale()
  const [apps, setApps] = useState<Workload[] | null>(null)
  const [error, setError] = useState('')
  const { uses, setUses } = draft

  useEffect(() => {
    let cancelled = false
    listWorkloads(projectId).then(
      (all) => {
        if (cancelled) return
        const usable = all.filter((app) => app.environmentId === environmentId && app.status !== 'deleting' && !app.requireKvm)
        setApps(usable)
        setUses((current) => current || usable[0]?.id || OTHER_IMAGE)
      },
      (cause) => { if (!cancelled) setError(apiError(cause)) },
    )
    return () => { cancelled = true }
  }, [projectId, environmentId, setUses, apiError])

  const image = uses === OTHER_IMAGE
  return (
    <>
      <FormField label={t('jobs.uses')} error={error} help={image ? undefined : t('jobs.usesHelp')}>
        {(field) => (
          <FormSelect
            id={field.id}
            className="w-full"
            value={uses}
            disabled={disabled || !apps}
            onValueChange={setUses}
            options={[...(apps ?? []).map((app) => ({ value: app.id, label: app.name })), { value: OTHER_IMAGE, label: t('jobs.otherImage') }]}
          />
        )}
      </FormField>
      {image ? (
        <FormField label={t('ui.image')}>
          {(field) => <Input {...field} required placeholder="alpine:3.20" autoComplete="off" spellCheck={false} value={draft.image} disabled={disabled} onChange={(event) => draft.setImage(event.target.value)} />}
        </FormField>
      ) : null}
      <FormField label={t('jobs.command')} help={t(image ? 'jobs.commandImageHelp' : 'jobs.commandHelp')}>
        {(field) => <Textarea {...field} required={!image} rows={2} className="nx-mono" placeholder="npm run report" autoComplete="off" spellCheck={false} value={draft.command} disabled={disabled} onChange={(event) => draft.setCommand(event.target.value)} />}
      </FormField>
    </>
  )
}

/** The three answers that most people leave as they are. */
export function LimitFields({ draft, disabled }: { draft: JobDraft; disabled?: boolean }) {
  const { t } = useLocale()
  return (
    <>
      <FormField label={t('jobs.policy')}>
        {(field) => (
          <FormSelect id={field.id} className="w-full" value={draft.policy} disabled={disabled} onValueChange={draft.setPolicy} options={[
            { value: 'forbid', label: t('jobs.policy.forbid') },
            { value: 'allow', label: t('jobs.policy.allow') },
            { value: 'replace', label: t('jobs.policy.replace') },
          ]} />
        )}
      </FormField>
      <div className="grid gap-5 sm:grid-cols-2">
        <FormField label={t('jobs.retries')}>
          {(field) => (
            <FormSelect id={field.id} className="w-full" value={draft.retries} disabled={disabled} onValueChange={draft.setRetries} options={[
              { value: '0', label: t('jobs.retries.none') },
              { value: '1', label: t('jobs.retries.once') },
              // Only the API can choose 2.
              ...(draft.retries === '2' ? [{ value: '2', label: t('jobs.retries.twice') }] : []),
              { value: '3', label: t('jobs.retries.three') },
            ]} />
          )}
        </FormField>
        <FormField label={t('jobs.timeout')} help={t('jobs.timeoutHelp')}>
          {(field) => <Input {...field} type="number" required min={1} max={1440} step="any" value={draft.minutes} disabled={disabled} onChange={(event) => draft.setMinutes(event.target.value)} />}
        </FormField>
      </div>
    </>
  )
}
