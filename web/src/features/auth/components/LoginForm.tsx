import { useEffect, useState, type FormEvent } from 'react'
import { create } from '@bufbuild/protobuf'
import { ConnectError, Code } from '@connectrpc/connect'
import { authClient } from '../../../auth-client'
import { GetCurrentUserRequestSchema, LoginRequestSchema } from '../../../gen/v1/auth_pb'
import { sessionStore, type SessionUser } from '../services/session'
import { Button } from '../../../shared/ui/Button'
import { FormField } from '../../../shared/ui/FormField'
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

export function LoginForm({ onAuthenticated }: LoginFormProps) {
  const { t, apiError } = useLocale()
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [needsTotp, setNeedsTotp] = useState(false)
  const [providers, setProviders] = useState<PublicSSOProvider[]>([])
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [totpCode, setTotpCode] = useState('')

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
      const response = await authClient.login(create(LoginRequestSchema, {
        email,
        password,
        totpCode: needsTotp ? totpCode : '',
      }))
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
    <form onSubmit={submit}>
      {error && <div className="error" role="alert">{error}</div>}
      <FormField
        id="login-email"
        name="email"
        label={t('auth.email')}
        type="email"
        required
        autoComplete="email"
        value={email}
        onChange={(event) => setEmail(event.target.value)}
      />
      <FormField
        id="login-password"
        name="password"
        label={t('auth.password')}
        type="password"
        required
        autoComplete="current-password"
        value={password}
        onChange={(event) => setPassword(event.target.value)}
      />
      {needsTotp ? (
        <FormField
          id="login-totp"
          name="totp"
          label={t('auth.totp')}
          inputMode="numeric"
          autoComplete="one-time-code"
          required
          value={totpCode}
          onChange={(event) => setTotpCode(event.target.value)}
          placeholder="123456"
        />
      ) : null}
      <Button type="submit" disabled={loading}>{loading ? t('auth.signingIn') : t('auth.signIn')}</Button>
      {providers.length > 0 ? (
        <div style={{ marginTop: 16, display: 'grid', gap: 8 }}>
          <p className="muted" style={{ margin: 0 }}>{t('auth.orSso')}</p>
          {providers.map((provider) => (
            <Button
              key={`${provider.kind}-${provider.id}`}
              type="button"
              variant="secondary"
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
