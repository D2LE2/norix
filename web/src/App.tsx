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
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'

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
          <main className="relative flex min-h-svh items-center justify-center bg-background px-4 py-10">
            <div
              aria-hidden
              className="pointer-events-none absolute inset-0 bg-[radial-gradient(ellipse_at_top,oklch(0.92_0.02_250),transparent_55%)] dark:bg-[radial-gradient(ellipse_at_top,oklch(0.28_0.04_260),transparent_55%)]"
            />
            <Card className="relative w-full max-w-md shadow-sm">
              <CardHeader className="gap-3">
                <div className="flex items-start justify-between gap-3">
                  <div className="flex items-center gap-2">
                    <div className="flex size-9 items-center justify-center rounded-lg bg-primary text-primary-foreground">
                      <PanelsTopLeft className="size-4" aria-hidden />
                    </div>
                    <div className="flex flex-col">
                      <span className="text-[10px] font-medium tracking-[0.14em] text-muted-foreground uppercase">
                        {t('auth.eyebrow')}
                      </span>
                      <span className="text-sm font-semibold tracking-tight">norix</span>
                    </div>
                  </div>
                  <LanguageToggle className="locale-toggle" />
                </div>
                <div className="flex flex-col gap-1.5">
                  <CardTitle className="text-xl">
                    <h1 className="text-xl font-semibold tracking-tight">
                      {configured === null
                        ? t('auth.checking')
                        : configured
                          ? t('auth.welcome')
                          : t('auth.createAdmin')}
                    </h1>
                  </CardTitle>
                  {configured !== null ? (
                    <CardDescription>
                      {configured ? t('auth.welcomeBody') : t('auth.setupBody')}
                    </CardDescription>
                  ) : null}
                </div>
              </CardHeader>
              <CardContent className="flex flex-col gap-4">
                {configured === null ? (
                  <div className="flex flex-col gap-2" aria-busy="true" aria-live="polite">
                    <Skeleton className="h-8 w-full" />
                    <Skeleton className="h-8 w-full" />
                    <Skeleton className="h-8 w-2/3" />
                    <span className="sr-only">{t('auth.checking')}</span>
                  </div>
                ) : (
                  <>
                    {error ? (
                      <Alert variant="destructive">
                        <AlertDescription>{error}</AlertDescription>
                      </Alert>
                    ) : null}
                    {configured
                      ? <LoginForm onAuthenticated={setUser} />
                      : (
                        <BootstrapForm
                          onConfigured={(createdUser) => {
                            setConfigured(true)
                            setUser(createdUser)
                          }}
                        />
                      )}
                  </>
                )}
              </CardContent>
            </Card>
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
