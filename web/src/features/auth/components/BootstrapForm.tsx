import { create } from '@bufbuild/protobuf'
import { useState, type FormEvent } from 'react'
import { Loader2Icon } from 'lucide-react'
import { authClient } from '../../../auth-client'
import { CreateInitialAdminRequestSchema } from '../../../gen/v1/auth_pb'
import { sessionStore, type SessionUser } from '../services/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'

interface BootstrapFormProps {
  onConfigured: (user: SessionUser | null) => void
}

export function BootstrapForm({ onConfigured }: BootstrapFormProps) {
  const { t, apiError } = useLocale()
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    const form = new FormData(event.currentTarget)
    const password = String(form.get('password') ?? '')
    const confirmation = String(form.get('confirmation') ?? '')

    if (password !== confirmation) {
      setError(t('auth.passwordMismatch'))
      return
    }
    if (password.length < 12) {
      setError(t('auth.passwordShort'))
      return
    }

    setLoading(true)
    try {
      const response = await authClient.createInitialAdmin(create(CreateInitialAdminRequestSchema, {
        organizationName: String(form.get('organization') ?? ''),
        adminName: String(form.get('name') ?? ''),
        adminEmail: String(form.get('email') ?? ''),
        adminPassword: password,
        bootstrapToken: String(form.get('token') ?? ''),
      }))
      const user: SessionUser | null = response.user ? {
        id: response.user.id,
        email: response.user.email,
        name: response.user.name,
        role: response.user.role,
      } : null
      if (response.token && user) sessionStore.save(response.token, user)
      onConfigured(user)
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : ''
      if (message.includes('BOOTSTRAP_TOKEN')) setError(t('auth.bootstrapTokenWrong'))
      else setError(message ? apiError(message) : t('auth.createAdminFailed'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <form className="flex flex-col gap-4" onSubmit={submit}>
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="setup-token">{t('auth.bootstrapToken')}</FieldLabel>
          <Input id="setup-token" name="token" required autoComplete="off" aria-describedby="setup-token-help" />
          <p id="setup-token-help" className="text-xs text-muted-foreground">{t('auth.bootstrapTokenHelp')}</p>
        </Field>
        <Field>
          <FieldLabel htmlFor="setup-organization">{t('auth.org')}</FieldLabel>
          <Input id="setup-organization" name="organization" required autoComplete="organization" />
        </Field>
        <Field>
          <FieldLabel htmlFor="setup-name">{t('auth.adminName')}</FieldLabel>
          <Input id="setup-name" name="name" required autoComplete="name" />
        </Field>
        <Field>
          <FieldLabel htmlFor="setup-email">{t('auth.email')}</FieldLabel>
          <Input id="setup-email" name="email" type="email" required autoComplete="email" />
        </Field>
        <Field>
          <FieldLabel htmlFor="setup-password">{t('auth.password')}</FieldLabel>
          <Input
            id="setup-password"
            name="password"
            type="password"
            required
            minLength={12}
            autoComplete="new-password"
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="setup-confirmation">{t('auth.confirmPassword')}</FieldLabel>
          <Input
            id="setup-confirmation"
            name="confirmation"
            type="password"
            required
            minLength={12}
            autoComplete="new-password"
          />
        </Field>
      </FieldGroup>

      <Button type="submit" className="w-full" disabled={loading}>
        {loading ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
        {loading ? t('auth.creating') : t('auth.createAdminBtn')}
      </Button>
    </form>
  )
}
