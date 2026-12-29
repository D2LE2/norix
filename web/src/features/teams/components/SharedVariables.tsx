import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { KeyRound, Plus, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import {
  deleteOrganizationSharedVariable,
  deleteTeamSharedVariable,
  listOrganizationSharedVariables,
  listTeamSharedVariables,
  upsertOrganizationSharedVariable,
  upsertTeamSharedVariable,
  type SharedVariableItem,
} from '../services/teams-api'

/** The variables that every app of the organization receives or, with `teamId`, the apps of a team. */
export function SharedVariables({ teamId, canChange }: { teamId?: string; canChange: boolean }) {
  const { t, apiError } = useLocale()
  const [items, setItems] = useState<SharedVariableItem[] | null>(null)
  const [error, setError] = useState('')
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState('')
  const title = t('sharedVars.title')

  const refresh = useCallback(async () => {
    try {
      setItems(await (teamId ? listTeamSharedVariables(teamId) : listOrganizationSharedVariables()))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [teamId, apiError])

  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    return () => window.clearTimeout(first)
  }, [refresh])

  const add = canChange ? () => setAdding(true) : undefined
  return (
    <>
      <LayerCard
        flush={!!items?.length}
        title={title}
        description={t(teamId ? 'teams.teamSharedVars.desc' : 'teams.sharedVars.desc')}
        actions={items?.length && add ? <Button type="button" variant="outline" onClick={add}><Plus data-icon="inline-start" aria-hidden />{t('project.vars.add')}</Button> : null}
      >
        {error ? (
          <ErrorState what={title} message={error} onRetry={() => void refresh()} />
        ) : !items ? (
          <LoadingRows rows={2} />
        ) : items.length ? (
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('project.vars.name')}</th>
                <th scope="col">{t('teams.sharedVars.value')}</th>
                <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {items.map((item) => (
                <tr key={item.key}>
                  <td className="nx-cell-primary nx-mono [overflow-wrap:anywhere]">{item.key}</td>
                  <td data-label={t('teams.sharedVars.value')} className="nx-mono [overflow-wrap:anywhere]">
                    {item.isSecret ? <span aria-label={t('project.vars.hidden')}>••••••••</span> : item.value}
                  </td>
                  <td className="nx-cell-actions">
                    {canChange ? <Button type="button" variant="ghost" size="icon" aria-label={t('ui.deleteName', { name: item.key })} onClick={() => setRemoving(item.key)}><Trash2 aria-hidden /></Button> : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <ResourceEmpty quiet={!!teamId} icon={<KeyRound />} title={t('teams.sharedVars.empty')} description={t(add ? 'project.vars.emptyHint' : 'projectDetail.sharedVars.readOnly')} actionLabel={add ? t('project.vars.add') : undefined} onAction={add} />
        )}
      </LayerCard>
      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent>
          {adding ? (
            <VariableForm
              save={(key, value, secret) => (teamId ? upsertTeamSharedVariable(teamId, key, value, secret) : upsertOrganizationSharedVariable(key, value, secret))}
              onClose={() => setAdding(false)}
              onSaved={refresh}
            />
          ) : null}
        </DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={!!removing}
        onOpenChange={(open) => { if (!open) setRemoving('') }}
        title={t('destroy.variableTitle')}
        description={t('destroy.variableBody', { name: removing })}
        actionLabel={t('common.delete')}
        onConfirm={() => (teamId ? deleteTeamSharedVariable(teamId, removing) : deleteOrganizationSharedVariable(removing))}
        success={t('teams.sharedVars.deleted')}
        onDone={refresh}
      />
    </>
  )
}

function VariableForm({ save, onClose, onSaved }: { save: (key: string, value: string, secret: boolean) => Promise<unknown>; onClose: () => void; onSaved: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [secret, setSecret] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    setBusy(true)
    setError('')
    try {
      await save(String(form.get('key')).trim(), String(form.get('value')), secret)
      toast.success(t('teams.sharedVars.saved'))
      onClose()
      await onSaved()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader><DialogTitle>{t('project.vars.add')}</DialogTitle><DialogDescription>{t('project.vars.addHint')}</DialogDescription></DialogHeader>
      <FormField label={t('project.vars.name')} error={error}>
        {(field) => <Input {...field} name="key" required autoFocus autoComplete="off" spellCheck={false} className="nx-mono" />}
      </FormField>
      <FormField label={t('teams.sharedVars.value')}>
        {(field) => <Input {...field} name="value" required type={secret ? 'password' : 'text'} autoComplete="off" spellCheck={false} className="nx-mono" />}
      </FormField>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" className="size-4 accent-primary" checked={secret} onChange={(event) => setSecret(event.target.checked)} />
        {t('project.vars.secret')}
      </label>
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('project.vars.save')}</Button>
      </DialogFooter>
    </form>
  )
}
