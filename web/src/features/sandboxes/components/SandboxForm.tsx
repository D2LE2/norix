import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { ProjectField } from '../../../shared/ui/ProjectField'
import { DURATIONS, TEMPLATES } from '../lib/sandbox'
import { createSandbox } from '../services/sandboxes-api'

export function SandboxForm({ projects, onClose }: { projects: Project[]; onClose: () => void }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [projectId, setProjectId] = useState(projects[0].id)
  const [template, setTemplate] = useState<string>('blank')
  const [duration, setDuration] = useState<string>('3600')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const made = await createSandbox({ projectId, name: name.trim(), template, ttlSeconds: Number(duration) })
      navigate(`/sandboxes/${made.id}`)
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('sandboxes.create')}</DialogTitle>
        <DialogDescription>{t('sandboxes.formHint')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('ui.name')}>
        {(field) => <Input {...field} required autoFocus autoComplete="off" maxLength={60} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      <ProjectField projects={projects} value={projectId} onChange={setProjectId} disabled={busy} />
      <FormField label={t('sandboxes.startsWith')}>
        {(field) => <FormSelect id={field.id} value={template} onValueChange={setTemplate} disabled={busy} className="w-full" options={TEMPLATES.map((item) => ({ value: item.value, label: t(item.label) }))} />}
      </FormField>
      <FormField label={t('sandboxes.deletedAfter')} help={t('sandboxes.deletedHelp')}>
        {(field) => <FormSelect id={field.id} value={duration} onValueChange={setDuration} disabled={busy} className="w-full" options={DURATIONS.map((item) => ({ value: item.value, label: t(item.label) }))} />}
      </FormField>
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy || !name.trim()}>{busy ? t('sandboxes.creating') : t('sandboxes.create')}</Button>
      </DialogFooter>
    </form>
  )
}
