import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { DomainRoute, Workload } from '../../../../gen/v1/workload_pb'
import { useLocale } from '../../../../shared/i18n'
import { LayerCard } from '../../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../../shared/ui/States'
import { StatusBadge } from '../../../../shared/ui/StatusBadge'
import { assignDomain, listDomains } from '../../../domains/services/domains-api'

export function AppDomains({ app }: { app: Workload }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [items, setItems] = useState<DomainRoute[] | null>(null)
  const [error, setError] = useState('')
  const [wrong, setWrong] = useState('')
  const [busy, setBusy] = useState(false)
  const { id, projectId } = app

  const refresh = useCallback(async () => {
    try {
      setItems((await listDomains(projectId)).filter((item) => item.workloadId === id))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [id, projectId, apiError])
  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    return () => window.clearTimeout(first)
  }, [refresh])

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setWrong('')
    try {
      const made = await assignDomain({ workloadId: id, hostname: String(new FormData(event.currentTarget).get('hostname') ?? '').trim() })
      // Its page says which DNS record is missing.
      navigate(`/domains/${made.id}`)
    } catch (cause) {
      setWrong(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <>
      {error ? <ErrorState what={t('nav.domains')} message={error} onRetry={() => void refresh()} /> : !items ? <LoadingRows rows={2} /> : null}
      {items?.length ? (
        <LayerCard flush title={t('nav.domains')}>
          <ul className="divide-y divide-[var(--nx-divider)]">
            {items.map((item) => (
              <li key={item.id}>
                <Link to={`/domains/${item.id}`} className="flex flex-wrap items-center justify-between gap-3 px-5 py-3 text-sm hover:bg-hover">
                  <strong className="min-w-0 [overflow-wrap:anywhere]">{item.hostname}</strong>
                  <StatusBadge status={item.status} />
                </Link>
              </li>
            ))}
          </ul>
        </LayerCard>
      ) : null}
      <LayerCard title={t('app.domains.add')} description={t('app.domains.hint')}>
        <form className="flex max-w-xl flex-col gap-4" onSubmit={(event) => void onSubmit(event)}>
          <Field>
            <FieldLabel htmlFor="app-hostname">{t('app.domains.name')}</FieldLabel>
            <Input id="app-hostname" name="hostname" required autoComplete="off" spellCheck={false} placeholder="app.localhost" />
          </Field>
          {wrong ? <p role="alert" className="text-sm text-err">{wrong}</p> : null}
          <Button type="submit" className="self-start" disabled={busy}>{t('app.domains.add')}</Button>
        </form>
      </LayerCard>
    </>
  )
}
