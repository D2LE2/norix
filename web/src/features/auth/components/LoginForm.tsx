import { useEffect, useState, type FormEvent } from 'react'
import { create } from '@bufbuild/protobuf'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { teamClient } from '../../../api/clients'
import { authClient } from '../../../auth-client'
import { GetCurrentUserRequestSchema, LoginRequestSchema, type User } from '../../../gen/v1/auth_pb'
import { EnableTOTPRequestSchema, VerifyTOTPRequestSchema } from '../../../gen/v1/team_pb'
import { useLocale } from '../../../shared/i18n'
import { CopyButton } from '../../../shared/ui/CopyButton'
import { FormField } from '../../../shared/ui/Form'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { sessionStore, type SessionUser } from '../services/session'

type Provider = { id: string; name: string; kind: 'oidc' | 'saml' }

function apiOrigin() {
  const configured = import.meta.env.VITE_NORIX_API_URL as string | undefined
  return configured && /^https?:\/\//.test(configured) ? configured.replace(/\/api\/?$/, '') : ''
}

const bearer = (token: string) => ({ headers: { Authorization: `Bearer ${token}` } })

const toSessionUser = (user?: User): SessionUser => ({
  id: user?.id ?? '', email: user?.email ?? '', name: user?.name ?? '', role: user?.role ?? 0,
})

async function listProviders(kind: Provider['kind']): Promise<Provider[]> {
  const response = await fetch(`${apiOrigin()}/auth/${kind}/providers`)
  if (!response.ok) return []
  const items = await response.json() as Array<{ id: string; name: string }>
  return (Array.isArray(items) ? items : []).map((item) => ({ ...item, kind }))
}

const SSO_BROWSER = 'norix.sso'

/** The number comes back with the session: a link that somebody else made does not have it (#678). */
function startSSO(kind: Provider['kind'], id: string) {
  const browser = Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) => byte.toString(16).padStart(2, '0')).join('')
  sessionStorage.setItem(SSO_BROWSER, browser)
  window.location.assign(`${apiOrigin()}/auth/${kind}/start?provider_id=${encodeURIComponent(id)}&browser=${browser}`)
}

/** Email and password first. The code of the phone is a second step, and only when the account has it. */
export function LoginForm({ onAuthenticated, initialEmail = '' }: { onAuthenticated: (user: SessionUser) => void; initialEmail?: string }) {
  const { t, apiError } = useLocale()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [providers, setProviders] = useState<Provider[]>([])
  const [email, setEmail] = useState(initialEmail)
  const [password, setPassword] = useState('')
  const [asksCode, setAsksCode] = useState(false)
  const [code, setCode] = useState('')
  // Set while a person who must have a second step is setting it up.
  const [enrollment, setEnrollment] = useState<{ token: string; secret: string; url: string } | null>(null)

  useEffect(() => {
    const answer = new URLSearchParams(window.location.hash.slice(1))
    const ssoToken = answer.get('sso_token')
    if (ssoToken) {
      const browser = sessionStorage.getItem(SSO_BROWSER)
      sessionStorage.removeItem(SSO_BROWSER)
      window.history.replaceState({}, '', '/login')
      if (browser && browser === answer.get('browser')) {
        void completeSSO(ssoToken)
        return
      }
      setError(t('auth.ssoOtherBrowser'))
    }
    const saml = new URLSearchParams(window.location.search).get('saml')
    if (saml) {
      startSSO('saml', saml)
      return
    }
    void Promise.all([listProviders('oidc'), listProviders('saml')])
      .then((lists) => setProviders(lists.flat()))
      .catch(() => setProviders([]))
  }, [])

  async function completeSSO(token: string) {
    setBusy(true)
    try {
      sessionStore.save(token, toSessionUser())
      const user = toSessionUser((await authClient.getCurrentUser(create(GetCurrentUserRequestSchema, {}))).user)
      sessionStore.save(token, user)
      onAuthenticated(user)
    } catch (cause) {
      sessionStore.clear()
      setError(apiError(cause))
      setBusy(false)
    }
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    setError('')
    setBusy(true)
    try {
      if (enrollment) {
        await teamClient.verifyTOTP(create(VerifyTOTPRequestSchema, { code: code.trim() }), bearer(enrollment.token))
        setEnrollment(null)
      }
      const response = await authClient.login(create(LoginRequestSchema, { email: email.trim(), password, totpCode: asksCode ? code.trim() : '' }))
      if (response.totpEnrollmentToken) {
        const key = await teamClient.enableTOTP(create(EnableTOTPRequestSchema, {}), bearer(response.totpEnrollmentToken))
        setEnrollment({ token: response.totpEnrollmentToken, secret: key.secret, url: key.otpauthUrl })
        setCode('')
        setAsksCode(true)
        return
      }
      const user = toSessionUser(response.user)
      sessionStore.save(response.token, user)
      onAuthenticated(user)
    } catch (cause) {
      if (cause instanceof Error && cause.message.includes('TOTP_REQUIRED')) setAsksCode(true)
      else setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  function goBack() {
    setAsksCode(false)
    setEnrollment(null)
    setCode('')
    setError('')
  }

  // The keys keep the forms apart: without them, the button to go back becomes the one that sends.
  if (asksCode) {
    return (
      <form key="code" className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
        {enrollment ? (
          <div className="flex flex-col gap-2 text-sm">
            <p>{t('auth.totpEnroll')}</p>
            <div className="flex items-center gap-2 rounded-lg bg-sunk px-3 py-2">
              <code className="min-w-0 flex-1 font-mono text-xs break-all">{enrollment.secret}</code>
              <CopyButton value={enrollment.secret} label={t('auth.copyKey')} />
            </div>
            <a href={enrollment.url} className="font-medium underline sm:hidden">{t('access.openApp')}</a>
          </div>
        ) : null}
        <FormField label={t('auth.totp')} help={t('auth.totpHint')} error={error}>
          {(field) => <Input {...field} name="totp" required autoFocus inputMode="numeric" autoComplete="one-time-code" disabled={busy} value={code} onChange={(event) => setCode(event.target.value)} />}
        </FormField>
        <Button type="submit" size="lg" className="w-full" disabled={busy}>{t(busy ? 'auth.signingIn' : 'auth.signIn')}</Button>
        <Button type="button" variant="ghost" className="w-full" disabled={busy} onClick={goBack}>{t('auth.back')}</Button>
      </form>
    )
  }

  return (
    <form key="password" className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <FormField label={t('auth.email')}>
        {(field) => <Input {...field} name="email" type="email" required autoComplete="username" disabled={busy} value={email} onChange={(event) => setEmail(event.target.value)} />}
      </FormField>
      <FormField label={t('auth.password')}>
        {(field) => <PasswordInput {...field} name="password" required autoComplete="current-password" disabled={busy} value={password} onChange={(event) => setPassword(event.target.value)} />}
      </FormField>
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <Button type="submit" size="lg" className="w-full" disabled={busy}>{t(busy ? 'auth.signingIn' : 'auth.signIn')}</Button>
      {providers.map((provider) => (
        <Button key={`${provider.kind}-${provider.id}`} type="button" variant="outline" className="w-full" disabled={busy} onClick={() => startSSO(provider.kind, provider.id)}>
          {t('auth.signInWith', { name: provider.name })}
        </Button>
      ))}
    </form>
  )
}
