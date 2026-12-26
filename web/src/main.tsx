import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App.tsx'
import { LocaleProvider } from './shared/i18n'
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
