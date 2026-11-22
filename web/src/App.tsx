import { create } from '@bufbuild/protobuf'
import { useEffect, useState } from 'react'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { PanelsTopLeft } from 'lucide-react'
import './App.css'
import { authClient } from './api/clients'
import { GetBootstrapStatusRequestSchema } from './gen/v1/auth_pb'
import { BootstrapForm } from './features/auth/components/BootstrapForm'
import { LoginForm } from './features/auth/components/LoginForm'
import { sessionStore, type SessionUser } from './features/auth/services/session'
import { logoutSession } from './features/auth/services/auth-api'
import { AuthenticatedRoutes } from './app/routes'
import { LanguageToggle, useLocale } from './shared/i18n'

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

  useEffect(() => {
    applyStoredTheme()
    void authClient.getBootstrapStatus(create(GetBootstrapStatusRequestSchema, {}))
      .then((response) => setConfigured(response.configured))
      .catch((cause) => setError(cause instanceof Error ? apiError(cause.message) : t('auth.reachError')))
  }, [apiError, t])

  async function signOut() {
    const token = sessionStore.getToken()
    if (token) {
      try { await logoutSession(token) } catch { /* clear local state even if backend is unavailable */ }
    }
    sessionStore.clear()
    setUser(null)
  }

  if (user) {
    return <AuthenticatedRoutes user={user} onSignOut={() => void signOut()} />
  }

  return (
    <Routes>
      <Route
        path="*"
        element={(
          <main className="norix-shell">
            <section className="auth-card">
              <div className="auth-card-locale">
                <LanguageToggle />
              </div>
              {configured === null ? (
                <div className="loading-row"><span className="spinner" aria-hidden /><span>{t('auth.checking')}</span></div>
              ) : (
                <>
                  <div className="auth-brand">
                    <div className="brand-mark" aria-hidden>
                      <PanelsTopLeft />
                    </div>
                    <span className="eyebrow">{t('auth.eyebrow')}</span>
                  </div>
                  <h1>{configured ? t('auth.welcome') : t('auth.createAdmin')}</h1>
                  <p>
                    {configured ? t('auth.welcomeBody') : t('auth.setupBody')}
                  </p>
                  {error && <div className="error" role="alert">{error}</div>}
                  {configured
                    ? <LoginForm onAuthenticated={setUser} />
                    : <BootstrapForm onConfigured={(createdUser) => {
                        setConfigured(true)
                        setUser(createdUser)
                      }} />}
                </>
              )}
            </section>
          </main>
        )}
      />
      <Route path="/" element={<Navigate to="/login" replace />} />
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
