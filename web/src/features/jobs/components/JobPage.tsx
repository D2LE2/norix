import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { CalendarClock, History, KeyRound, LayoutGrid, Loader2Icon, Pause, Play, Settings2 } from 'lucide-react'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Role } from '../../../gen/v1/auth_pb'
import type { Job, JobRun } from '../../../gen/v1/job_pb'
import { useLocale, type TFn } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { LogViewer } from '../../../shared/ui/LogViewer'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { sessionStore } from '../../auth/services/session'
import type { ResourceChrome } from '../../dashboard/resource-chrome'
import { weekday } from '../../databases/lib/backup-schedule'
import { ENV_MASK, EnvVarsEditor, envRowsToMap } from '../../projects/components/EnvVarsEditor'
import { getProjectPage } from '../../projects/services/project-page-api'
import { MoreOptions } from '../../resources/ConfigureResourcePage'
import { duration, isActive, JOB_STATES, jobState, RUN_STATES } from '../lib/job-state'
import { readSchedule, timeIn, writeSchedule } from '../lib/schedule'
import { deleteJob, getJob, getJobRun, listJobRuns, runJob, updateJob, type JobInput } from '../services/jobs-api'
import { LimitFields, useJobDraft, WhatFields } from './JobFields'
import { ScheduleFields } from './ScheduleFields'

const REFRESH_MS = 3000
const SECTIONS = ['runs', 'variables', 'settings']

/** A scheduled job: when it runs, how each run ended, its variables and its settings (#482). */
export function JobPage() {
  const { projectId = '', jobId = '', section = '' } = useParams()
  if (section && !SECTIONS.includes(section)) return <Navigate to={`/projects/${projectId}/jobs/${jobId}`} replace />
  return <JobView key={jobId} projectId={projectId} jobId={jobId} section={section} />
}

function JobView({ projectId, jobId, section }: { projectId: string; jobId: string; section: string }) {
  const { t, locale, apiError } = useLocale()
  const navigate = useNavigate()
  const [found, setFound] = useState<{ job: Job; runs: JobRun[] } | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [openRun, setOpenRun] = useState<JobRun | null>(null)
  const [changing, setChanging] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [projectName, setProjectName] = useState('')
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  const refresh = useCallback(async () => {
    try {
      const [job, runs] = await Promise.all([getJob(jobId), listJobRuns(jobId)])
      setFound({ job, runs })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [jobId, apiError])
  useRefresh(refresh, REFRESH_MS)
  useEffect(() => {
    // Only for the path above: the page works without it.
    getProjectPage(projectId).then((page) => setProjectName(page.name), () => undefined)
  }, [projectId])

  const project = `/projects/${projectId}`
  const failure = error ? <ErrorState what={t('jobs.kind')} message={error} onRetry={() => void refresh()} /> : null
  if (!found) {
    return (
      <ResourceWorkspace chrome={null}>
        <h1 className="sr-only">{t('jobs.kind')}</h1>
        {failure ?? <LoadingRows rows={4} />}
        {failure ? <Button asChild variant="outline" className="self-start"><Link to={project}>{t('project.back')}</Link></Button> : null}
      </ResourceWorkspace>
    )
  }

  const { job, runs } = found
  const base = `${project}/jobs/${job.id}`
  const state = jobState(job)
  const running = isActive(job.lastRun)

  async function act(work: () => Promise<unknown>, done: string) {
    setBusy(true)
    try {
      await work()
      toast.success(done)
      await refresh()
    } catch (cause) {
      toast.error(apiError(cause))
    } finally {
      setBusy(false)
    }
  }
  const start = () => act(() => runJob(job.id), t('jobs.started'))
  const pause = () => act(() => updateJob(job, { paused: !job.paused }), t(job.paused ? 'jobs.activated' : 'jobs.pausedDone'))

  const chrome: ResourceChrome = {
    id: job.id,
    name: job.name,
    kind: t('jobs.kind'),
    status: state,
    statusLabel: t(JOB_STATES[state].label),
    crumbs: [{ label: t('nav.projects'), to: '/projects' }, { label: projectName || t('ui.project'), to: project }, { label: job.name }],
    actions: canChange ? (
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" disabled={busy} onClick={() => void pause()}>
          {job.paused ? <Play data-icon="inline-start" aria-hidden /> : <Pause data-icon="inline-start" aria-hidden />}
          {t(job.paused ? 'jobs.activate' : 'jobs.pause')}
        </Button>
        <Button type="button" variant={section === 'variables' || section === 'settings' ? 'outline' : 'default'} disabled={busy || (running && job.concurrencyPolicy === 'forbid')} onClick={() => void start()}>
          {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" aria-hidden /> : <Play data-icon="inline-start" aria-hidden />}
          {t('jobs.runNow')}
        </Button>
      </div>
    ) : undefined,
    menu: {
      groups: [
        {
          items: [
            { to: base, label: t('infra.node.menu.overview'), icon: LayoutGrid, end: true },
            { to: `${base}/runs`, label: t('jobs.runs'), icon: History },
            { to: `${base}/variables`, label: t('application.menu.envVars'), icon: KeyRound },
            { to: `${base}/settings`, label: t('ui.settings'), icon: Settings2 },
          ],
        },
      ],
    },
  }

  const failed = state === 'failed' ? job.lastRun : undefined
  const orphan = !job.workloadId && !job.image

  return (
    <ResourceWorkspace chrome={chrome} summary={sentence(job, t, locale)}>
      {failure}
      {orphan ? <p role="alert" className="rounded-2xl bg-err-wash px-(--nx-pad) py-4 text-sm">{t('jobs.orphan')} <Link to={`${base}/settings`} className="underline underline-offset-4">{t('ui.settings')}</Link></p> : null}
      {section === 'runs' ? (
        <LayerCard flush title={t('jobs.runs')} description={t('jobs.runsHint')}>
          <Runs runs={runs} onOpen={setOpenRun} />
        </LayerCard>
      ) : section === 'variables' ? (
        <Variables key={job.variableNames.join()} job={job} canChange={canChange} onSaved={refresh} />
      ) : section === 'settings' ? (
        <>
          <Settings job={job} canChange={canChange} onSaved={refresh} />
          <LayerCard title={t('jobs.delete')} description={t('jobs.deleteHint')}>
            <Button type="button" variant="destructive" disabled={!canChange} onClick={() => setRemoving(true)}>{t('jobs.delete')}</Button>
          </LayerCard>
        </>
      ) : (
        <>
          {failed ? (
            <section role="alert" className="rounded-2xl bg-err-wash px-(--nx-pad) py-4 text-sm">
              <h2 className="mb-1 font-[650]">{t('jobs.lastFailed')}</h2>
              <p className="text-fg-dim [overflow-wrap:anywhere]">{apiError(failed.error)}</p>
              <div className="mt-4 flex flex-wrap gap-2">
                <Button type="button" size="sm" variant="outline" onClick={() => setOpenRun(failed)}>{t('jobs.seeWhy')}</Button>
                {canChange ? <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => void start()}>{t('jobs.runAgain')}</Button> : null}
              </div>
            </section>
          ) : null}
          <LayerCard title={t('jobs.when')} actions={<CalendarClock className="size-5 text-fg-faint" aria-hidden />}>
            <Facts rows={[
              [t('jobs.when.text'), sentence(job, t, locale)],
              [t('jobs.when.next'), job.paused ? t('jobs.whenPaused') : job.nextAt ? `${timeIn(job.timeZone, job.nextAt, locale)} (${job.timeZone})` : t('jobs.neverRuns')],
            ]} />
            {canChange ? <Button type="button" variant="outline" className="mt-4" onClick={() => setChanging(true)}>{t('jobs.changeWhen')}</Button> : null}
          </LayerCard>
          <LayerCard title={t('jobs.what')}>
            <Facts rows={[
              [t('jobs.uses'), job.workloadId ? <Link to={`${project}/workloads/${job.workloadId}`} className="underline underline-offset-4">{job.workloadName}</Link> : job.image || '—'],
              [t('jobs.command'), job.command ? <code className="nx-mono whitespace-pre-wrap">{job.command}</code> : t('jobs.commandOfImage')],
            ]} />
          </LayerCard>
          <LayerCard flush title={t('jobs.lastRuns')}>
            <Runs runs={runs.slice(0, 5)} onOpen={setOpenRun} />
            {runs.length > 5 ? <p className="border-t border-[var(--nx-divider)] px-(--nx-pad) py-3 text-sm"><Link to={`${base}/runs`} className="underline underline-offset-4">{t('jobs.allRuns')}</Link></p> : null}
          </LayerCard>
        </>
      )}

      {/* The list of the page has the newest state of the run that is open. */}
      <RunDialog run={runs.find((run) => run.id === openRun?.id) ?? openRun} onClose={() => setOpenRun(null)} />
      <Dialog open={changing} onOpenChange={setChanging}>
        <DialogContent>{changing ? <WhenForm job={job} onClose={() => setChanging(false)} onSaved={async () => { setChanging(false); await refresh() }} /> : null}</DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={removing}
        onOpenChange={setRemoving}
        title={t('jobs.deleteTitle')}
        description={t('jobs.deleteBody', { name: job.name })}
        confirmText={job.name}
        actionLabel={t('jobs.delete')}
        onConfirm={() => deleteJob(job.id)}
        success={t('jobs.deleted', { name: job.name })}
        onDone={() => navigate(project)}
      />
    </ResourceWorkspace>
  )
}

/** When it runs, in words. */
function sentence(job: Job, t: TFn, locale: string): string {
  const schedule = readSchedule(job.schedule)
  switch (schedule.every) {
    case 'quarter':
      return t('jobs.text.quarter')
    case 'hour':
      return t('jobs.text.hour')
    case 'day':
      return t('jobs.text.day', { time: schedule.time })
    case 'week':
      return t('jobs.text.week', { day: weekday(schedule.day, locale), time: schedule.time })
    case 'other':
      return t('jobs.text.other', { cron: job.schedule })
  }
}

function Facts({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-2">
      {rows.map(([name, value]) => (
        <div key={name} className="min-w-0">
          <dt className="text-fg-dim">{name}</dt>
          <dd className="[overflow-wrap:anywhere]">{value}</dd>
        </div>
      ))}
    </dl>
  )
}

function RunState({ run }: { run: JobRun }) {
  const { t } = useLocale()
  const state = RUN_STATES[run.status]
  return <StatusBadge status={run.status} tone={state?.tone} label={state ? t(state.label) : undefined} />
}

function Runs({ runs, onOpen }: { runs: JobRun[]; onOpen: (run: JobRun) => void }) {
  const { t, locale } = useLocale()
  if (runs.length === 0) return <p className="p-(--nx-pad) text-sm text-fg-dim">{t('jobs.noRuns')}</p>
  return (
    <table className="nx-table nx-table--stack">
      <thead>
        <tr>
          <th scope="col">{t('ui.state')}</th>
          <th scope="col">{t('jobs.origin')}</th>
          <th scope="col">{t('jobs.startedAt')}</th>
          <th scope="col">{t('jobs.took')}</th>
          <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
        </tr>
      </thead>
      <tbody>
        {runs.map((run) => {
          const when = new Date(run.startedAt || run.createdAt).toLocaleString(locale)
          return (
            <tr key={run.id}>
              <td className="nx-cell-primary"><RunState run={run} /></td>
              <td data-label={t('jobs.origin')}>{t(run.manual ? 'jobs.origin.hand' : 'jobs.origin.schedule')}</td>
              <td data-label={t('jobs.startedAt')}>{when}</td>
              <td data-label={t('jobs.took')}>{duration(t, run)}</td>
              <td className="nx-cell-actions">
                <Button type="button" size="sm" variant="outline" aria-label={t('jobs.seeRun', { when })} onClick={() => onOpen(run)}>{t('home.need.open')}</Button>
              </td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}

/** What a run wrote. While it runs, the text grows. */
function RunDialog({ run, onClose }: { run: JobRun | null; onClose: () => void }) {
  return (
    <Dialog open={run !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-3xl">{run ? <RunLog key={run.id} run={run} /> : null}</DialogContent>
    </Dialog>
  )
}

function RunLog({ run }: { run: JobRun }) {
  const { t, locale, apiError } = useLocale()
  const [log, setLog] = useState<string | null>(null)
  const [error, setError] = useState('')
  const active = isActive(run)
  const { id } = run
  const refresh = useCallback(async () => {
    try {
      setLog((await getJobRun(id)).log)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [id, apiError])
  // When the run ends, the time changes and the last lines arrive.
  useRefresh(refresh, active ? REFRESH_MS : 3_600_000)

  return (
    <>
      <DialogHeader>
        <DialogTitle>{t('jobs.runTitle', { when: new Date(run.startedAt || run.createdAt).toLocaleString(locale) })}</DialogTitle>
        <DialogDescription>
          {[duration(t, run), run.nodeName ? t('jobs.onNode', { node: run.nodeName }) : '', run.attempt > 1 ? t('jobs.attempt', { n: run.attempt }) : ''].filter((part) => part && part !== '—').join(' · ')}
        </DialogDescription>
      </DialogHeader>
      <RunState run={run} />
      {run.error ? <p className="text-sm text-err [overflow-wrap:anywhere]">{apiError(run.error)}</p> : null}
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : <LogViewer text={log ?? ''} label={t('jobs.wrote')} loading={log === null} emptyMessage={t(active ? 'jobs.nothingYet' : 'jobs.wroteNothing')} />}
    </>
  )
}

/** Saves a form once at a time, and says it. */
function useSave(job: Job, onSaved: () => Promise<void>) {
  const { t, apiError } = useLocale()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const save = async (patch: JobInput, variables?: Record<string, string>) => {
    setBusy(true)
    setError('')
    try {
      await updateJob(job, patch, variables)
      toast.success(t('jobs.saved'))
      await onSaved()
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }
  return { busy, error, save }
}

function SaveError({ text }: { text: string }) {
  return text ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{text}</p> : null
}

function WhenForm({ job, onClose, onSaved }: { job: Job; onClose: () => void; onSaved: () => Promise<void> }) {
  const { t } = useLocale()
  const [schedule, setSchedule] = useState(() => readSchedule(job.schedule))
  const { busy, error, save } = useSave(job, onSaved)
  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => { event.preventDefault(); void save({ schedule: writeSchedule(schedule) }) }}>
      <DialogHeader>
        <DialogTitle>{t('jobs.changeWhen')}</DialogTitle>
        <DialogDescription>{job.name}</DialogDescription>
      </DialogHeader>
      <ScheduleFields value={schedule} zone={job.timeZone} onChange={setSchedule} disabled={busy} />
      <SaveError text={error} />
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('ui.saveChanges')}</Button>
      </DialogFooter>
    </form>
  )
}

function Settings({ job, canChange, onSaved }: { job: Job; canChange: boolean; onSaved: () => Promise<void> }) {
  const { t } = useLocale()
  const draft = useJobDraft(job)
  const { busy, error, save } = useSave(job, onSaved)
  const disabled = busy || !canChange
  return (
    <LayerCard title={t('ui.settings')} description={canChange ? undefined : t('jobs.onlyAdmins')}>
      <form onSubmit={(event: FormEvent) => { event.preventDefault(); void save(draft.input) }}>
        <div className="flex flex-col gap-6">
          <WhatFields draft={draft} projectId={job.projectId} environmentId={job.environmentId} disabled={disabled} />
          <ScheduleFields value={draft.schedule} zone={draft.zone} onChange={draft.setSchedule} disabled={disabled} />
          <FormField label={t('ui.name')}>
            {(field) => <Input {...field} required maxLength={100} autoComplete="off" value={draft.name} disabled={disabled} onChange={(event) => draft.setName(event.target.value)} />}
          </FormField>
        </div>
        <MoreOptions><LimitFields draft={draft} disabled={disabled} /></MoreOptions>
        <div className="mt-6 flex flex-col gap-4">
          <SaveError text={error} />
          {canChange ? <Button type="submit" size="lg" className="self-start" disabled={busy}>{t('ui.saveChanges')}</Button> : null}
        </div>
      </form>
    </LayerCard>
  )
}

function Variables({ job, canChange, onSaved }: { job: Job; canChange: boolean; onSaved: () => Promise<void> }) {
  const { t } = useLocale()
  const [rows, setRows] = useState(() => job.variableNames.map((key) => ({ key, value: ENV_MASK })))
  const { busy, error, save } = useSave(job, onSaved)

  function onSubmit(event: FormEvent) {
    event.preventDefault()
    const wanted = envRowsToMap(rows)
    const gone = job.variableNames.filter((name) => !(name in wanted)).map((name) => [name, ''])
    const written = Object.entries(wanted).filter(([, value]) => value !== ENV_MASK)
    void save({}, Object.fromEntries([...gone, ...written]))
  }

  return (
    <LayerCard title={t('application.menu.envVars')} description={t(job.workloadId ? 'jobs.varsOfApp' : 'jobs.vars', { name: job.workloadName })}>
      {canChange ? (
        <form onSubmit={onSubmit}>
          <EnvVarsEditor idPrefix="job-env" rows={rows} onChange={setRows} hint={t('jobs.varsHelp')} />
          <div className="mt-6 flex flex-col gap-4">
            <SaveError text={error} />
            <Button type="submit" size="lg" className="self-start" disabled={busy}>{t('ui.saveChanges')}</Button>
          </div>
        </form>
      ) : job.variableNames.length ? (
        <ul className="nx-mono text-sm">{job.variableNames.map((name) => <li key={name}>{name}</li>)}</ul>
      ) : (
        <p className="text-sm text-fg-dim">{t('jobs.noVars')}</p>
      )}
    </LayerCard>
  )
}
