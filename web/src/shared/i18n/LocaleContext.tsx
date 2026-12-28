import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import {
  formatMessage,
  loadMessages,
  localizeApiError,
  LOCALE_STORAGE_KEY,
  readStoredLocale,
  type Locale,
  type MessageKey,
} from './messages'

export type TFn = (key: MessageKey, vars?: Record<string, string | number>) => string

interface LocaleContextValue {
  locale: Locale
  setLocale: (locale: Locale) => void
  t: TFn
  apiError: (cause: unknown) => string
}

const LocaleContext = createContext<LocaleContextValue | null>(null)

export function LocaleProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(() => readStoredLocale())

  const setLocale = useCallback((next: Locale) => {
    // Without the texts yet, the page would change to the other language in pieces.
    void loadMessages(next).then(() => setLocaleState(next), () => undefined)
    window.localStorage.setItem(LOCALE_STORAGE_KEY, next)
    document.documentElement.lang = next
  }, [])

  useEffect(() => {
    document.documentElement.lang = locale
  }, [locale])

  const t = useCallback<TFn>(
    (key, vars) => formatMessage(locale, key, vars),
    [locale],
  )

  const apiError = useCallback(
    (cause: unknown) => localizeApiError(locale, cause),
    [locale],
  )

  const value = useMemo(
    () => ({ locale, setLocale, t, apiError }),
    [locale, setLocale, t, apiError],
  )

  return <LocaleContext.Provider value={value}>{children}</LocaleContext.Provider>
}

export function useLocale() {
  const ctx = useContext(LocaleContext)
  if (!ctx) {
    throw new Error('useLocale must be used within LocaleProvider')
  }
  return ctx
}

export function LanguageToggle({ className }: { className?: string }) {
  const { locale, setLocale, t } = useLocale()
  return (
    <label className={className ?? 'locale-toggle'} title={t('lang.switch')}>
      <span className="sr-only">{t('lang.switch')}</span>
      <select
        aria-label={t('lang.switch')}
        value={locale}
        onChange={(event) => setLocale(event.target.value === 'es' ? 'es' : 'en')}
      >
        <option value="en">{t('lang.en')}</option>
        <option value="es">{t('lang.es')}</option>
      </select>
    </label>
  )
}
