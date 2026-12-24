import { useEffect, useState, type FormEvent } from 'react'
import { create } from '@bufbuild/protobuf'
import { ConnectError, Code } from '@connectrpc/connect'
import { Loader2Icon } from 'lucide-react'
import { authClient } from '../../../auth-client'
import { teamClient } from '../../../api/clients'
import { GetCurrentUserRequestSchema, LoginRequestSchema } from '../../../gen/v1/auth_pb'
import { EnableTOTPRequestSchema, VerifyTOTPRequestSchema } from '../../../gen/v1/team_pb'
import { sessionStore, type SessionUser } from '../services/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'

interface LoginFormProps {
  onAuthenticated: (user: SessionUser) => void
}

interface PublicSSOProvider {
  id: string
  name: string
  kind: 'oidc' | 'saml'
}

function apiOrigin() {
  const configured = import.meta.env.VITE_NORIX_API_URL as string | undefined
  if (configured && /^https?:\/\//.test(configured)) {
    return configured.replace(/\/api\/?$/, '')
  }
  return ''
}

const bearer = (token: string) => ({ headers: { Authorization: `Bearer ${token}` } })

export function LoginForm({ onAuthenticated }: LoginFormProps) {
  const { t, apiError } = useLocale()
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [needsTotp, setNeedsTotp] = useState(false)
  const [providers, setProviders] = useState<PublicSSOProvider[]>([])
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [totpCode, setTotpCode] = useState('')
  // Set while a user who must have 2FA is setting it up.
  const [enrollment, setEnrollment] = useState<{ token: string; secret: string } | null>(null)

  useEffect(() => {
    const params = new URLSearchParams(window.location.search)
    const ssoToken = params.get('sso_token')
    if (ssoToken) {
      void completeSSO(ssoToken)
      return
    }
    const base = apiOrigin()
    void Promise.all([
      fetch(`${base}/auth/oidc/providers`).then(async (response) => {
        if (!response.ok) return [] as PublicSSOProvider[]
        const items = await response.json() as Array<{ id: string; name: string }>
        return (Array.isArray(items) ? items : []).map((p) => ({ ...p, kind: 'oidc' as const }))
      }),
      fetch(`${base}/auth/saml/providers`).then(async (response) => {
        if (!response.ok) return [] as PublicSSOProvider[]
        const items = await response.json() as Array<{ id: string; name: string }>
        return (Array.isArray(items) ? items : []).map((p) => ({ ...p, kind: 'saml' as const }))
      }),
    ])
      .then(([oidc, saml]) => setProviders([...oidc, ...saml]))
      .catch(() => setProviders([]))
  }, [])

  async function completeSSO(token: string) {
    setLoading(true)
    setError('')
    try {
      sessionStore.save(token, { id: '', email: '', name: '', role: 0 })
      const me = await authClient.getCurrentUser(create(GetCurrentUserRequestSchema, {}))
      const user: SessionUser = {
        id: me.user?.id ?? '',
        email: me.user?.email ?? '',
        name: me.user?.name ?? '',
        role: me.user?.role ?? 0,
      }
      sessionStore.save(token, user)
      window.history.replaceState({}, '', '/login')
      onAuthenticated(user)
    } catch (cause) {
      sessionStore.clear()
      setError(cause instanceof Error ? apiError(cause.message) : t('auth.ssoFailed'))
    } finally {
      setLoading(false)
    }
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    setLoading(true)

    try {
      if (enrollment) {
        await teamClient.verifyTOTP(create(VerifyTOTPRequestSchema, { code: totpCode }), bearer(enrollment.token))
        setEnrollment(null)
      }
      const response = await authClient.login(create(LoginRequestSchema, {
        email,
        password,
        totpCode: needsTotp ? totpCode : '',
      }))
      if (response.totpEnrollmentToken) {
        const { secret } = await teamClient.enableTOTP(
          create(EnableTOTPRequestSchema, {}),
          bearer(response.totpEnrollmentToken),
        )
        setEnrollment({ token: response.totpEnrollmentToken, secret })
        setTotpCode('')
        setNeedsTotp(true)
        return
      }
      const user: SessionUser = {
        id: response.user?.id ?? '',
        email: response.user?.email ?? '',
        name: response.user?.name ?? '',
        role: response.user?.role ?? 0,
      }
      sessionStore.save(response.token, user)
      onAuthenticated(user)
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : t('auth.signInFailed')
      const isTotpRequired =
        message.includes('TOTP_REQUIRED') ||
        (cause instanceof ConnectError && cause.code === Code.FailedPrecondition && message.includes('TOTP'))
      if (isTotpRequired) {
        setNeedsTotp(true)
        setError(t('auth.totpHint'))
      } else {
        setError(apiError(message))
      }
    } finally {
      setLoading(false)
    }
  }

  function startSSO(provider: PublicSSOProvider) {
    const base = apiOrigin()
    const path = provider.kind === 'saml' ? '/auth/saml/start' : '/auth/oidc/start'
    window.location.href = `${base}${path}?provider_id=${encodeURIComponent(provider.id)}`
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
          <FieldLabel htmlFor="login-email">{t('auth.email')}</FieldLabel>
          <Input
            id="login-email"
            name="email"
            type="email"
            required
            autoComplete="email"
            value={email}
            onChange={(event) => setEmail(event.target.value)}
            aria-invalid={Boolean(error) && !needsTotp}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="login-password">{t('auth.password')}</FieldLabel>
          <Input
            id="login-password"
            name="password"
            type="password"
            required
            autoComplete="current-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
          />
        </Field>
        {enrollment ? (
          <Alert>
            <AlertDescription>
              {t('auth.totpEnroll')}
              <code className="mt-2 block break-all font-mono text-xs">{enrollment.secret}</code>
            </AlertDescription>
          </Alert>
        ) : null}
        {needsTotp ? (
          <Field>
            <FieldLabel htmlFor="login-totp">{t('auth.totp')}</FieldLabel>
            <Input
              id="login-totp"
              name="totp"
              inputMode="numeric"
              autoComplete="one-time-code"
              required
              value={totpCode}
              onChange={(event) => setTotpCode(event.target.value)}
              placeholder="123456"
            />
          </Field>
        ) : null}
      </FieldGroup>

      <Button type="submit" className="w-full" disabled={loading}>
        {loading ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
        {loading ? t('auth.signingIn') : t('auth.signIn')}
      </Button>

      {providers.length > 0 ? (
        <div className="flex flex-col gap-2">
          <p className="text-center text-xs text-muted-foreground">{t('auth.orSso')}</p>
          {providers.map((provider) => (
            <Button
              key={`${provider.kind}-${provider.id}`}
              type="button"
              variant="outline"
              disabled={loading}
              onClick={() => startSSO(provider)}
            >
              {t('auth.signInWith', { name: provider.name })}
            </Button>
          ))}
        </div>
      ) : null}
    </form>
  )
}
