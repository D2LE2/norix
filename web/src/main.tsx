import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App.tsx'
import { loadMessages, LocaleProvider, readStoredLocale } from './shared/i18n'
import { TooltipProvider } from '@/components/ui/tooltip'
import { ErrorBoundary } from './shared/ui/ErrorBoundary'
import { Toaster } from '@/components/ui/sonner'

// A part of the panel could not be downloaded: a short network cut, or Norix was updated and the old
// files are gone. The browser does not repeat a failed import, so reload, but not in a loop (#549).
window.addEventListener('vite:preloadError', () => {
  const last = Number(sessionStorage.getItem('norix-reload') ?? 0)
  if (Date.now() - last < 15_000) return
  sessionStorage.setItem('norix-reload', String(Date.now()))
  window.location.reload()
})

// Another person signed in, or this one left, in another tab: this page still shows what it had, but its next
// action would be of the other session. The event only comes from other tabs.
window.addEventListener('storage', ({ key }) => {
  if (key === 'norix_session_user') window.location.reload()
})

// Without them the page is in English, which is better than no page.
await loadMessages(readStoredLocale()).catch(() => undefined)

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <LocaleProvider>
      <TooltipProvider>
        <ErrorBoundary>
          <App />
        </ErrorBoundary>
        <Toaster position="bottom-right" closeButton />
      </TooltipProvider>
    </LocaleProvider>
  </StrictMode>,
)
