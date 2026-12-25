import { Component, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { useLocale } from '../i18n'

function LoadError() {
  const { t } = useLocale()
  return (
    <section role="alert" className="flex min-h-[50vh] flex-col items-center justify-center gap-3 p-6 text-center">
      <h1 className="text-xl font-semibold tracking-tight">{t('shell.loadError')}</h1>
      <p className="max-w-md text-sm text-muted-foreground">{t('shell.loadErrorHint')}</p>
      <Button type="button" onClick={() => window.location.reload()}>{t('shell.reload')}</Button>
    </section>
  )
}

/** Shows a message instead of a blank page. It tries again when `page` changes. */
export class ErrorBoundary extends Component<{ children: ReactNode; page?: string }, { failed: boolean }> {
  state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  componentDidUpdate(previous: { page?: string }) {
    if (this.state.failed && previous.page !== this.props.page) this.setState({ failed: false })
  }

  render() {
    return this.state.failed ? <LoadError /> : this.props.children
  }
}
