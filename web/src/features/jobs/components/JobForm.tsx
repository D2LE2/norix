import type { FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormEnd, MoreOptions, useCreate, type Target } from '../../resources/ConfigureResourcePage'
import { createJob } from '../services/jobs-api'
import { LimitFields, useJobDraft, WhatFields } from './JobFields'
import { ScheduleFields } from './ScheduleFields'

/** New resource > Your code > Scheduled job (#482). */
export function JobForm({ target, back }: { target: Target; back: string }) {
  const { t } = useLocale()
  const navigate = useNavigate()
  const { busy, error, run } = useCreate()
  const draft = useJobDraft()

  function onSubmit(event: FormEvent) {
    event.preventDefault()
    void run(async () => {
      const job = await createJob({ ...draft.input, projectId: target.projectId, environmentId: target.environmentId }, {})
      navigate(`/projects/${target.projectId}/jobs/${job.id}`)
    })
  }

  return (
    <form onSubmit={onSubmit}>
      <div className="flex flex-col gap-5">
        <WhatFields draft={draft} projectId={target.projectId} environmentId={target.environmentId} disabled={busy} />
        <ScheduleFields value={draft.schedule} zone={draft.zone} onChange={draft.setSchedule} disabled={busy} />
        <FormField label={t('ui.name')}>
          {(field) => <Input {...field} required maxLength={100} autoComplete="off" value={draft.name} disabled={busy} onChange={(event) => draft.setName(event.target.value)} />}
        </FormField>
      </div>
      <MoreOptions>
        <LimitFields draft={draft} disabled={busy} />
      </MoreOptions>
      <FormEnd busy={busy} error={error} back={back} label={t('jobs.create')} disabled={!draft.uses || !target.environmentId} />
    </form>
  )
}
