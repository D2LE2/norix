import { useEffect, useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { acceptInvitation, openInvitation } from '../../teams/services/people-api'

/** Someone with the link of an invitation chooses a name and a password, and then signs in (#305). */
export function InvitationForm({ token, onAccepted }: { token: string; onAccepted: (email: string) => void }) {
  const { t, apiError } = useLocale()
  const [invitation, setInvitation] = useState<{ email: string; organization: string } | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    openInvitation(token).then(setInvitation, (cause) => setError(apiError(cause)))
  }, [token, apiError])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const password = String(form.get('password'))
    if (password.length < 12) return setError(t('auth.passwordShort'))
    setBusy(true)
    setError('')
    try {
      await acceptInvitation(token, String(form.get('name')).trim(), password)
      onAccepted(invitation?.email ?? '')
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      {invitation ? (
        <>
          <p className="text-sm [overflow-wrap:anywhere]">{t('access.join.body', { organization: invitation.organization, email: invitation.email })}</p>
          <input type="hidden" name="email" autoComplete="username" value={invitation.email} readOnly />
          <FormField label={t('access.join.name')}>{(field) => <Input {...field} name="name" required autoFocus autoComplete="name" maxLength={100} />}</FormField>
          <FormField label={t('auth.password')} help={t('auth.passwordHelp')}>{(field) => <PasswordInput {...field} name="password" required autoComplete="new-password" />}</FormField>
          <Button type="submit" size="lg" className="w-full" disabled={busy}>{t('access.join.go')}</Button>
        </>
      ) : error ? <p className="text-sm">{t('access.join.ask')}</p> : null}
    </form>
  )
}
