import { useCallback, useEffect, useState } from 'react'
import { ScrollText, Send } from 'lucide-react'
import { Link } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { Role } from '../../../gen/v1/auth_pb'
import type { AuditEvent } from '../../../gen/v1/audit_pb'
import { useLocale } from '../../../shared/i18n'
import { relativeAge } from '../../../shared/lib/format'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { sessionStore } from '../../auth/services/session'
import { auditText } from '../lib/audit'
import { listAudit } from '../services/outside-api'
import '../../../shared/i18n/outside'

/** Who did what (#485). Only owners and admins can see it. */
export function AuditPage() {
  const { t } = useLocale()
  const role = sessionStore.getUser()?.role
  const allowed = role === Role.OWNER || role === Role.ADMIN
  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="nx-title">{t('nav.audit')}</h1>
          <p className="text-sm text-fg-dim">{t('audit.subtitle')}</p>
        </div>
        {allowed ? <Button asChild variant="outline"><Link to="/audit/outside"><Send data-icon="inline-start" aria-hidden />{t('sinks.open')}</Link></Button> : null}
      </header>
      {allowed ? <Events /> : <NotAllowed />}
    </section>
  )
}

export function NotAllowed() {
  const { t } = useLocale()
  return <ResourceEmpty framed icon={<ScrollText />} title={t('audit.onlyAdmins')} description={t('audit.onlyAdminsHint')} />
}

function Events() {
  const { t, apiError } = useLocale()
  const [events, setEvents] = useState<AuditEvent[] | null>(null)
  const [more, setMore] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(async (before?: AuditEvent) => {
    setBusy(true)
    try {
      const page = await listAudit(before?.id)
      setEvents((known) => (before ? [...(known ?? []), ...page.events] : page.events))
      setMore(page.more)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
    setBusy(false)
  }, [apiError])
  useEffect(() => {
    const first = window.setTimeout(() => void load())
    return () => window.clearTimeout(first)
  }, [load])

  return (
    <>
      {error ? <ErrorState what={t('nav.audit')} message={error} onRetry={() => void load(events?.at(-1))} /> : null}
      {!events ? (
        error ? null : <LoadingRows rows={6} columns={3} />
      ) : events.length ? (
        <LayerCard flush aria-label={t('nav.audit')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('audit.who')}</th>
                <th scope="col">{t('audit.what')}</th>
                <th scope="col">{t('audit.when')}</th>
              </tr>
            </thead>
            <tbody>
              {events.map((event) => {
                const at = new Date(Number(event.at) * 1000)
                return (
                  <tr key={String(event.id)}>
                    <td className="nx-cell-primary"><span className="[overflow-wrap:anywhere]" title={event.actorEmail || undefined}>{event.actorName || event.actorEmail || 'Norix'}</span></td>
                    <td data-label={t('audit.what')}><span className="[overflow-wrap:anywhere]">{auditText(t, event)}</span></td>
                    <td data-label={t('audit.when')}><time dateTime={at.toISOString()} title={at.toLocaleString()}>{relativeAge(t, at.toISOString())}</time></td>
                  </tr>
                )
              })}
            </tbody>
          </table>
          {more ? <div className="border-t border-[var(--nx-divider)] px-(--nx-pad) py-3"><Button type="button" variant="outline" disabled={busy} onClick={() => void load(events.at(-1))}>{t('audit.older')}</Button></div> : null}
        </LayerCard>
      ) : (
        <ResourceEmpty framed icon={<ScrollText />} title={t('audit.empty')} description={t('audit.emptyHint')} />
      )}
    </>
  )
}
