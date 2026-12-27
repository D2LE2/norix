import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Copy, UserPlus } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { cancelInvitation, changeRole, getPeople, invite, removePerson, type GrantableRole, type Invitation, type People, type Person } from '../services/people-api'

const ROLE: Record<string, MessageKey> = { owner: 'access.role.owner', admin: 'access.role.admin', member: 'access.role.member' }
const CAN: Record<string, MessageKey> = { owner: 'access.can.owner', admin: 'access.can.admin', member: 'access.can.member' }

export function PeopleSection({ canChange }: { canChange: boolean }) {
  const { t, locale, apiError } = useLocale()
  const [found, setFound] = useState<People | null>(null)
  const [error, setError] = useState('')
  const [inviting, setInviting] = useState(false)
  const [editing, setEditing] = useState<Person | null>(null)
  const [removing, setRemoving] = useState<Person | null>(null)
  const [cancelling, setCancelling] = useState<Invitation | null>(null)

  const refresh = useCallback(async () => {
    try {
      setFound(await getPeople())
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    return () => window.clearTimeout(first)
  }, [refresh])

  if (!found) return error ? <ErrorState what={t('access.people')} message={error} onRetry={() => void refresh()} /> : <LoadingRows rows={3} columns={4} />

  return (
    <>
      {error ? <ErrorState what={t('access.people')} message={error} onRetry={() => void refresh()} /> : null}
      <LayerCard
        flush
        title={t('access.people')}
        description={t('access.peopleHint')}
        actions={canChange ? <Button type="button" onClick={() => setInviting(true)}><UserPlus data-icon="inline-start" aria-hidden />{t('access.invite')}</Button> : null}
      >
        <table className="nx-table nx-table--stack">
          <thead>
            <tr>
              <th scope="col">{t('access.person')}</th>
              <th scope="col">{t('access.can')}</th>
              <th scope="col">{t('access.signIn')}</th>
              <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
            </tr>
          </thead>
          <tbody>
            {found.people.map((person) => (
              <tr key={person.id}>
                <td className="nx-cell-primary [overflow-wrap:anywhere]">
                  {person.name}{person.id === found.me ? ` (${t('access.you')})` : ''}
                  <span className="block text-sm font-normal text-fg-dim">{person.email}</span>
                </td>
                <td data-label={t('access.can')}>
                  {t(ROLE[person.role])}
                  <span className="block text-sm text-fg-dim">{t(CAN[person.role])}</span>
                </td>
                <td data-label={t('access.signIn')}>
                  {t(person.sso ? 'access.withCompany' : 'access.withPassword')}
                  {person.sso ? null : <span className="block text-sm text-fg-dim">{t(person.two_step ? 'access.twoStepOn' : 'access.twoStepOff')}</span>}
                </td>
                <td className="nx-cell-actions">
                  {canChange && person.role !== 'owner' && person.id !== found.me ? (
                    <div className="flex justify-end gap-2">
                      <Button type="button" size="sm" variant="outline" onClick={() => setEditing(person)}>{t('access.changeRole')}</Button>
                      <Button type="button" size="sm" variant="ghost" onClick={() => setRemoving(person)}>{t('access.remove')}</Button>
                    </div>
                  ) : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </LayerCard>

      {found.invitations.length ? (
        <LayerCard flush title={t('access.invitations')} description={t('access.invitationsHint')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('teams.memberEmail')}</th>
                <th scope="col">{t('access.can')}</th>
                <th scope="col">{t('ui.state')}</th>
                <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {found.invitations.map((item) => (
                <tr key={item.id}>
                  <td className="nx-cell-primary [overflow-wrap:anywhere]">{item.email}</td>
                  <td data-label={t('access.can')}>{t(ROLE[item.role])}</td>
                  <td data-label={t('ui.state')}>
                    <StatusBadge
                      status={item.expired ? 'failed' : 'pending'}
                      label={item.expired ? t('access.expired') : t('access.waiting', { date: new Date(item.expires_at).toLocaleDateString(locale) })}
                    />
                  </td>
                  <td className="nx-cell-actions">
                    <div className="flex justify-end"><Button type="button" size="sm" variant="ghost" onClick={() => setCancelling(item)}>{t('access.cancelInvitation')}</Button></div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </LayerCard>
      ) : null}

      <Dialog open={inviting} onOpenChange={setInviting}>
        <DialogContent>{inviting ? <InviteForm onClose={() => setInviting(false)} onCreated={refresh} /> : null}</DialogContent>
      </Dialog>
      <Dialog open={!!editing} onOpenChange={(open) => { if (!open) setEditing(null) }}>
        <DialogContent>{editing ? <RoleForm person={editing} onClose={() => setEditing(null)} onSaved={refresh} /> : null}</DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={!!removing}
        onOpenChange={(open) => { if (!open) setRemoving(null) }}
        title={t('access.removeTitle', { name: removing?.name ?? '' })}
        description={t(removing?.sso ? 'access.removeCompany' : 'access.removeBody')}
        confirmText={removing?.email}
        actionLabel={t('access.remove')}
        onConfirm={() => removePerson(removing?.id ?? '')}
        success={t('access.removed')}
        onDone={refresh}
      />
      <ConfirmDestructiveDialog
        open={!!cancelling}
        onOpenChange={(open) => { if (!open) setCancelling(null) }}
        title={t('access.cancelTitle')}
        description={t('access.cancelBody', { email: cancelling?.email ?? '' })}
        actionLabel={t('access.cancelInvitation')}
        onConfirm={() => cancelInvitation(cancelling?.id ?? '')}
        success={t('access.cancelled')}
        onDone={refresh}
      />
    </>
  )
}

function RoleField({ value, onChange }: { value: GrantableRole; onChange: (role: GrantableRole) => void }) {
  const { t } = useLocale()
  return (
    <FormField label={t('access.can')} help={t(CAN[value])}>
      {(field) => (
        <FormSelect id={field.id} value={value} onValueChange={(role) => onChange(role as GrantableRole)} options={[{ value: 'member', label: t(ROLE.member) }, { value: 'admin', label: t(ROLE.admin) }]} />
      )}
    </FormField>
  )
}

function InviteForm({ onClose, onCreated }: { onClose: () => void; onCreated: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<GrantableRole>('member')
  const [link, setLink] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      setLink(await invite(email.trim(), role))
      void onCreated()
    } catch (cause) {
      setError(apiError(cause))
    }
    setBusy(false)
  }

  if (link) {
    return (
      <div className="flex min-w-0 flex-col gap-5">
        <DialogHeader>
          <DialogTitle>{t('access.linkTitle')}</DialogTitle>
          <DialogDescription>{t('access.linkBody', { email: email.trim() })}</DialogDescription>
        </DialogHeader>
        <SecretText value={link} testId="invitation-link" />
        <DialogFooter><Button type="button" variant="outline" onClick={onClose}>{t('access.close')}</Button></DialogFooter>
      </div>
    )
  }
  return (
    <form className="flex flex-col gap-5" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('access.invite')}</DialogTitle>
        <DialogDescription>{t('access.inviteBody')}</DialogDescription>
      </DialogHeader>
      <FormField label={t('teams.memberEmail')} error={error}>
        {(field) => <Input {...field} type="email" required autoFocus autoComplete="off" value={email} onChange={(event) => setEmail(event.target.value)} />}
      </FormField>
      <RoleField value={role} onChange={setRole} />
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('access.createLink')}</Button>
      </DialogFooter>
    </form>
  )
}

/** Something that the panel shows only once, with a button to copy it. */
export function SecretText({ value, testId }: { value: string; testId: string }) {
  const { t } = useLocale()
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <pre data-testid={testId} className="nx-mono rounded-lg bg-[var(--nx-well)] px-4 py-3 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">{value}</pre>
      <Button
        type="button"
        className="self-start"
        onClick={() => {
          // Without HTTPS a browser has no clipboard; the text is on the screen.
          if (!navigator.clipboard) return void toast.error(t('nodes.new.copyFailed'))
          navigator.clipboard.writeText(value).then(() => toast.success(t('common.copied')), () => toast.error(t('nodes.new.copyFailed')))
        }}
      >
        <Copy data-icon="inline-start" aria-hidden />{t('ui.copy')}
      </Button>
    </div>
  )
}

function RoleForm({ person, onClose, onSaved }: { person: Person; onClose: () => void; onSaved: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [role, setRole] = useState<GrantableRole>(person.role === 'admin' ? 'admin' : 'member')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    try {
      await changeRole(person.id, role)
      toast.success(t('access.roleSaved'))
      onClose()
      await onSaved()
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }
  return (
    <form className="flex flex-col gap-5" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('access.changeRole')}</DialogTitle>
        <DialogDescription>{person.name} · {person.email}</DialogDescription>
      </DialogHeader>
      <RoleField value={role} onChange={setRole} />
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy || role === person.role}>{t('access.save')}</Button>
      </DialogFooter>
    </form>
  )
}
