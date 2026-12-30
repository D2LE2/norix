import { useState, type FormEvent } from 'react'
import { create } from '@bufbuild/protobuf'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { authClient } from '../../../auth-client'
import { CreateInitialAdminRequestSchema } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { sessionStore, type SessionUser } from '../services/session'

const MIN_PASSWORD = 12

/** The first account of the panel. The link of the installer brings its token (#296). */
export function BootstrapForm({ token: linkToken, onConfigured }: { token: string; onConfigured: (user: SessionUser | null) => void }) {
  const { t, apiError } = useLocale()
  const [error, setError] = useState('')
  const [short, setShort] = useState(false)
  const [badToken, setBadToken] = useState(false)
  const [busy, setBusy] = useState(false)
  const asksToken = !linkToken || badToken

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const text = (name: string) => String(form.get(name) ?? '').trim()
    const password = String(form.get('password') ?? '')
    setError('')
    setShort(password.length < MIN_PASSWORD)
    if (password.length < MIN_PASSWORD) return
    setBusy(true)
    try {
      const { user, token } = await authClient.createInitialAdmin(create(CreateInitialAdminRequestSchema, {
        organizationName: text('organization') || text('name'),
        adminName: text('name'),
        adminEmail: text('email'),
        adminPassword: password,
        bootstrapToken: asksToken ? text('token') : linkToken,
      }))
      const created = user ? { id: user.id, email: user.email, name: user.name, role: user.role } : null
      if (token && created) sessionStore.save(token, created)
      onConfigured(created)
    } catch (cause) {
      if (cause instanceof Error && cause.message.includes('BOOTSTRAP_TOKEN')) setBadToken(true)
      else setError(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
      {asksToken ? (
        <FormField label={t('auth.bootstrapToken')} help={t('auth.bootstrapTokenHelp')} error={badToken ? t('auth.bootstrapTokenWrong') : ''}>
          {(field) => <Input {...field} name="token" required autoComplete="off" spellCheck={false} className="font-mono" disabled={busy} />}
        </FormField>
      ) : null}
      <FormField label={t('access.join.name')}>
        {(field) => <Input {...field} name="name" required autoComplete="name" maxLength={100} disabled={busy} />}
      </FormField>
      <FormField label={t('auth.email')}>
        {(field) => <Input {...field} name="email" type="email" required autoComplete="username" disabled={busy} />}
      </FormField>
      <FormField label={t('auth.password')} help={t('auth.passwordHelp')} error={short ? t('auth.passwordShort') : ''}>
        {(field) => <PasswordInput {...field} name="password" required autoComplete="new-password" disabled={busy} />}
      </FormField>
      <details>
        <summary className="cursor-pointer text-sm text-fg-dim">{t('auth.orgName')}</summary>
        <FormField className="mt-4" label={t('auth.org')} help={t('auth.orgHelp')}>
          {(field) => <Input {...field} name="organization" autoComplete="organization" maxLength={100} disabled={busy} />}
        </FormField>
      </details>
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <Button type="submit" size="lg" className="w-full" disabled={busy}>{t(busy ? 'auth.creating' : 'auth.createAccount')}</Button>
    </form>
  )
}
