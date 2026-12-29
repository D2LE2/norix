import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { Workload } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { changes } from '../../../shared/lib/changes'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { stripAutoscaleKeys } from '../lib/autoscale-env'
import type { ProjectPage } from '../services/project-page-api'
import { duplicateWorkload } from '../services/projects-api'

/** The same app in another environment, stopped, so that its variables can be changed first (#617). */
export function DuplicateApp({ app, environments, onClose }: { app: Workload; environments: ProjectPage['environments']; onClose: () => void }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [environmentId, setEnvironmentId] = useState(environments[0]?.id ?? '')
  const [name, setName] = useState(app.name)
  const [omitted, setOmitted] = useState<string[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const keys = Object.keys(stripAutoscaleKeys(app.envVars)).sort()

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const made = await duplicateWorkload({ id: app.id, environmentId, name: name.trim(), omitVariables: omitted })
      changes.emit()
      toast.success(t('app.duplicate.done', { name: made.name }))
      onClose()
      navigate(`/projects/${app.projectId}/workloads/${made.id}/environment-variables`)
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('app.duplicate.title', { name: app.name })}</DialogTitle>
        <DialogDescription>{t('app.duplicate.body')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('appTemplates.environment')}>
        {(field) => <FormSelect id={field.id} className="w-full" value={environmentId} onValueChange={setEnvironmentId} options={environments.map((item) => ({ value: item.id, label: item.name }))} />}
      </FormField>
      <FormField label={t('ui.name')}>
        {(field) => <Input {...field} required autoComplete="off" spellCheck={false} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      {keys.length ? (
        <fieldset className="flex min-w-0 flex-col gap-2">
          <legend className="mb-2 text-sm font-medium text-fg-dim">{t('app.duplicate.variables')}</legend>
          <div className="flex max-h-48 flex-col gap-2 overflow-y-auto">
            {keys.map((key) => (
              <label key={key} className="flex items-center gap-2 text-sm">
                <input type="checkbox" className="size-4 shrink-0 accent-primary" checked={!omitted.includes(key)} onChange={(event) => setOmitted(event.target.checked ? omitted.filter((item) => item !== key) : [...omitted, key])} />
                <span className="min-w-0 font-mono text-xs break-all">{key}</span>
              </label>
            ))}
          </div>
          <p className="text-xs text-fg-faint">{t('app.duplicate.variablesHelp')}</p>
        </fieldset>
      ) : null}
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy || !name.trim()}>{t('app.duplicate.go')}</Button>
      </DialogFooter>
    </form>
  )
}
