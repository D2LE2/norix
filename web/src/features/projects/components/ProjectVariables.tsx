import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { KeyRound, Loader2Icon, Plus, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { sessionStore } from '../../auth/services/session'
import {
  deleteEnvironmentSharedVariable,
  deleteProjectSharedVariable,
  listEnvironmentSharedVariables,
  listProjectSharedVariables,
  upsertEnvironmentSharedVariable,
  upsertProjectSharedVariable,
  type ScopedVariableItem,
} from '../services/projects-api'
import type { ProjectPage } from '../services/project-page-api'

/** The whole project, and not one of its environments. */
const PROJECT = 'project'

type Row = ScopedVariableItem & { scope: string }

/** Owners and admins. */
const canChange = () => [1, 2].includes(sessionStore.getUser()?.role ?? 0)

/** The variables that the apps of a project share, with who receives each one (#299). */
export function ProjectVariables({ project }: { project: ProjectPage }) {
  const { t, apiError } = useLocale()
  const [rows, setRows] = useState<Row[] | null>(null)
  const [error, setError] = useState('')
  const [adding, setAdding] = useState(false)
  const [gone, setGone] = useState<Row | null>(null)
  const id = project.id
  // The page reads the project again and again: only a change of its environments matters here.
  const environments = project.environments.map((item) => item.id).join(' ')

  const refresh = useCallback(async () => {
    try {
      const lists = await Promise.all([
        listProjectSharedVariables(id).then((items) => items.map((item) => ({ ...item, scope: PROJECT }))),
        ...environments.split(' ').filter(Boolean).map(async (scope) => (await listEnvironmentSharedVariables(id, scope)).map((item) => ({ ...item, scope }))),
      ])
      setRows(lists.flat().sort((a, b) => a.key.localeCompare(b.key)))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [id, environments, apiError])

  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    return () => window.clearTimeout(first)
  }, [refresh])

  const receives = (scope: string) =>
    scope === PROJECT ? t('project.vars.everyApp') : t('project.vars.appsOf', { name: project.environments.find((item) => item.id === scope)?.name ?? '' })
  const mayChange = canChange()
  const add = mayChange ? (
    <Button type="button" onClick={() => setAdding(true)}>
      <Plus data-icon="inline-start" aria-hidden />
      {t('project.vars.add')}
    </Button>
  ) : null

  return (
    <>
      <LayerCard flush={!!rows?.length} title={t('resources.list.sharedVars')} description={t('project.vars.description')} actions={rows?.length ? add : null}>
        {error ? (
          <ErrorState what={t('resources.list.sharedVars')} message={error} onRetry={() => void refresh()} />
        ) : !rows ? (
          <LoadingRows rows={3} />
        ) : rows.length === 0 ? (
          <ResourceEmpty
            icon={<KeyRound />}
            title={t('projectDetail.sharedVars.empty')}
            description={t(mayChange ? 'project.vars.emptyHint' : 'projectDetail.sharedVars.readOnly')}
            actionLabel={mayChange ? t('project.vars.add') : undefined}
            onAction={mayChange ? () => setAdding(true) : undefined}
          />
        ) : (
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('project.vars.name')}</th>
                <th scope="col">{t('projectDetail.sharedVars.value')}</th>
                <th scope="col">{t('project.vars.who')}</th>
                {mayChange ? <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th> : null}
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr key={`${row.scope}:${row.key}`}>
                  <td className="nx-cell-primary nx-mono [overflow-wrap:anywhere]">{row.key}</td>
                  <td data-label={t('projectDetail.sharedVars.value')} className="nx-mono [overflow-wrap:anywhere]">
                    {row.isSecret ? <span aria-label={t('project.vars.hidden')}>••••••••</span> : row.value}
                  </td>
                  <td data-label={t('project.vars.who')}>{receives(row.scope)}</td>
                  {mayChange ? (
                    <td className="nx-cell-actions">
                      <Button type="button" variant="ghost" size="icon" aria-label={t('ui.deleteName', { name: row.key })} onClick={() => setGone(row)}>
                        <Trash2 aria-hidden />
                      </Button>
                    </td>
                  ) : null}
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </LayerCard>

      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent>
          <AddVariable
            project={project}
            onCancel={() => setAdding(false)}
            onSaved={() => {
              setAdding(false)
              void refresh()
            }}
          />
        </DialogContent>
      </Dialog>

      <ConfirmDestructiveDialog
        open={!!gone}
        onOpenChange={(open) => { if (!open) setGone(null) }}
        title={t('destroy.variableTitle')}
        description={t('destroy.variableBody', { name: gone?.key ?? '' })}
        actionLabel={t('common.delete')}
        onConfirm={async () => {
          if (!gone) return
          if (gone.scope === PROJECT) await deleteProjectSharedVariable(id, gone.key)
          else await deleteEnvironmentSharedVariable(id, gone.scope, gone.key)
        }}
        success={t('projectDetail.sharedVars.deleted')}
        onDone={refresh}
      />
    </>
  )
}

function AddVariable({ project, onCancel, onSaved }: { project: ProjectPage; onCancel: () => void; onSaved: () => void }) {
  const { t, apiError } = useLocale()
  const [scope, setScope] = useState(PROJECT)
  const [secret, setSecret] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const key = String(form.get('key') ?? '').trim()
    const value = String(form.get('value') ?? '')
    setBusy(true)
    setError('')
    try {
      if (scope === PROJECT) await upsertProjectSharedVariable(project.id, key, value, secret)
      else await upsertEnvironmentSharedVariable(project.id, scope, key, value, secret)
      toast.success(t('projectDetail.sharedVars.saved'))
      onSaved()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void onSubmit(event)}>
      <DialogHeader>
        <DialogTitle>{t('project.vars.add')}</DialogTitle>
        <DialogDescription>{t('project.vars.addHint')}</DialogDescription>
      </DialogHeader>
      <Field>
        <FieldLabel htmlFor="variable-key">{t('project.vars.name')}</FieldLabel>
        <Input id="variable-key" name="key" required autoFocus autoComplete="off" spellCheck={false} className="nx-mono" />
      </Field>
      <Field>
        <FieldLabel htmlFor="variable-value">{t('projectDetail.sharedVars.value')}</FieldLabel>
        <Input id="variable-value" name="value" required type={secret ? 'password' : 'text'} autoComplete="off" spellCheck={false} className="nx-mono" />
      </Field>
      <Field>
        <FieldLabel htmlFor="variable-scope">{t('project.vars.who')}</FieldLabel>
        <FormSelect
          id="variable-scope"
          value={scope}
          onValueChange={setScope}
          options={[
            { value: PROJECT, label: t('project.vars.everyApp') },
            ...project.environments.map((item) => ({ value: item.id, label: t('project.vars.appsOf', { name: item.name }) })),
          ]}
        />
      </Field>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" className="size-4 accent-primary" checked={secret} onChange={(event) => setSecret(event.target.checked)} />
        {t('project.vars.secret')}
      </label>
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel} disabled={busy}>{t('common.cancel')}</Button>
        <Button type="submit" disabled={busy}>
          {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" aria-hidden /> : null}
          {t('project.vars.save')}
        </Button>
      </DialogFooter>
    </form>
  )
}
