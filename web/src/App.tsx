import { create } from '@bufbuild/protobuf'
import { lazy, Suspense, useEffect, useState } from 'react'
import { BrowserRouter, Navigate, Route, Routes, useNavigate } from 'react-router-dom'
import { authClient } from './api/clients'
import { GetBootstrapStatusRequestSchema } from './gen/v1/auth_pb'
import { BootstrapForm } from './features/auth/components/BootstrapForm'
import { InvitationForm } from './features/auth/components/InvitationForm'
import { LoginForm } from './features/auth/components/LoginForm'
import { sessionStore, type SessionUser } from './features/auth/services/session'
import { logoutSession } from './features/auth/services/auth-api'
import { LanguageToggle, useLocale } from './shared/i18n'
import { NorixMark } from './shared/ui/NorixMark'
import { LoadingRows } from './shared/ui/States'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

// The sign-in page does not need the rest of the panel (#380).
const AuthenticatedRoutes = lazy(() => import('./app/routes').then((m) => ({ default: m.AuthenticatedRoutes })))

function applyStoredTheme() {
  const stored = window.localStorage.getItem('norix-theme')
  const dark = stored
    ? stored === 'dark'
    : window.matchMedia('(prefers-color-scheme: dark)').matches
  document.documentElement.classList.toggle('dark', dark)
}

function AuthGate() {
  const { t, apiError } = useLocale()
  const [configured, setConfigured] = useState<boolean | null>(null)
  const [error, setError] = useState('')
  const [user, setUser] = useState<SessionUser | null>(() => sessionStore.getUser())
  const navigate = useNavigate()
  // The link of an invitation: the token is after the #, so no server or proxy log has it.
  const [invitation, setInvitation] = useState(() => (window.location.pathname === '/invitation' ? window.location.hash.slice(1) : ''))
  const [invited, setInvited] = useState('')
  // The link that the installer prints has the installation token, also after the #.
  const [setupToken] = useState(() => /^#setup=([0-9a-f]{32})$/.exec(window.location.hash)?.[1] ?? '')

  useEffect(() => {
    applyStoredTheme()
    void authClient.getBootstrapStatus(create(GetBootstrapStatusRequestSchema, {}))
      .then((response) => setConfigured(response.configured))
      .catch((cause) => setError(apiError(cause)))
  }, [apiError, t])

  async function signOut() {
    const token = sessionStore.getToken()
    if (token) {
      try { await logoutSession(token) } catch { /* clear local state even if backend is unavailable */ }
    }
    sessionStore.clear()
    setUser(null)
  }

  if (user && !invitation) {
    return (
      <Suspense fallback={<LoadingRows rows={6} className="mx-auto mt-16 max-w-5xl px-4" />}>
        <AuthenticatedRoutes user={user} onSignOut={() => void signOut()} />
      </Suspense>
    )
  }

  const title = error ? t('auth.noAnswer')
    : configured === null ? t('auth.checking')
    : invitation ? t('access.join.title')
    : configured ? t('auth.signIn') : t('auth.createTitle')
  const body = error || configured === null || invitation ? ''
    : invited ? t('access.join.done')
    : configured ? window.location.host : t('auth.createBody')

  return (
    <Routes>
      <Route path="/" element={<Navigate to="/login" replace />} />
      <Route
        path="*"
        element={(
          <main className="flex min-h-svh flex-col items-center bg-background px-4 py-10 sm:justify-center">
            <div className="flex w-full max-w-sm flex-col gap-8">
              <div className="flex items-center justify-between gap-3">
                <span className="flex items-center gap-2 text-lg font-semibold tracking-tight">
                  <NorixMark className="size-7 text-brand-text" />
                  norix
                </span>
                <LanguageToggle className="locale-toggle" />
              </div>
              <header>
                <h1 className="nx-title">{title}</h1>
                {body ? <p className="mt-1 text-sm text-fg-dim [overflow-wrap:anywhere]">{body}</p> : null}
              </header>
              {error ? (
                <div className="flex flex-col gap-4">
                  <p role="alert" className="text-sm text-err">{error}</p>
                  <Button type="button" onClick={() => window.location.reload()}>{t('shell.reload')}</Button>
                </div>
              ) : configured === null ? (
                <div className="flex flex-col gap-3" aria-busy="true">
                  <Skeleton className="h-9 w-full" />
                  <Skeleton className="h-9 w-full" />
                </div>
              ) : invitation ? (
                <InvitationForm
                  token={invitation}
                  onAccepted={(email) => {
                    // Someone else can be signed in on this computer.
                    sessionStore.clear()
                    setUser(null)
                    setInvited(email)
                    setInvitation('')
                    void navigate('/login', { replace: true })
                  }}
                />
              ) : configured ? (
                <LoginForm onAuthenticated={setUser} initialEmail={invited} />
              ) : (
                <BootstrapForm
                  token={setupToken}
                  onConfigured={(created) => {
                    setConfigured(true)
                    setUser(created)
                    void navigate('/welcome', { replace: true })
                  }}
                />
              )}
            </div>
          </main>
        )}
      />
    </Routes>
  )
}

function App() {
  return (
    <BrowserRouter>
      <AuthGate />
    </BrowserRouter>
  )
}

export default App
