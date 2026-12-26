import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { KeyRound } from 'lucide-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import {
  getSharedVariableUsageStats,
  type SharedVariableUsageStats,
} from '../teams/services/teams-api'
import { useLocale } from '../../shared/i18n'

export function SharedVariablesUsageCard() {
  const { t } = useLocale()
  const [stats, setStats] = useState<SharedVariableUsageStats | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let cancelled = false
    void getSharedVariableUsageStats()
      .then((value) => {
        if (!cancelled) setStats(value)
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err))
      })
    return () => {
      cancelled = true
    }
  }, [])

  return (
    <Card>
      <CardHeader className="pb-3">
        <CardTitle className="flex items-center gap-2 text-base">
          <KeyRound className="size-4" aria-hidden />
          {t('sharedVars.title')}
        </CardTitle>
        <CardDescription>
          {t('sharedVars.desc')}{' '}
          <Link className="underline underline-offset-4" to="/teams">
            {t('sharedVars.manage')}
          </Link>
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {error ? <p className="text-sm text-destructive">{error}</p> : null}
        {!stats && !error ? <p className="text-sm text-muted-foreground">{t('ui.loading')}</p> : null}
        {stats ? (
          <>
            <div className="flex flex-wrap gap-2">
              <Badge variant="secondary">{t('sharedVars.keys', { count: stats.totalKeys })}</Badge>
              <Badge variant="secondary">{t('sharedVars.refs', { count: stats.totalRefs })}</Badge>
              <Badge variant="outline">{t('sharedVars.apps', { count: stats.appsWithRefs })}</Badge>
            </div>
            <div className="grid gap-1 text-xs text-muted-foreground sm:grid-cols-2">
              {Object.entries(stats.keysByScope).map(([scope, count]) => (
                <div key={scope} className="flex justify-between gap-2">
                  <span>{scope}</span>
                  <span className="font-mono">{count}</span>
                </div>
              ))}
            </div>
            {stats.topKeysByRefCount.length > 0 ? (
              <div>
                <p className="mb-1 text-xs font-medium">{t('sharedVars.top')}</p>
                <ul className="space-y-1 text-xs">
                  {stats.topKeysByRefCount.slice(0, 5).map((item) => (
                    <li key={`${item.storeId}:${item.key}`} className="flex justify-between gap-2 font-mono">
                      <span>
                        {item.scopeType}/{item.key}
                      </span>
                      <span>×{item.refCount}</span>
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}
            {stats.unusedSharedKeys.length > 0 ? (
              <p className="text-xs text-muted-foreground">
                {t('sharedVars.unused', { count: stats.unusedSharedKeys.length })}
              </p>
            ) : (
              <p className="text-xs text-muted-foreground">{t('sharedVars.allUsed')}</p>
            )}
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}
