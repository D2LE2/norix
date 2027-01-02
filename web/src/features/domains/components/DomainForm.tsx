import { useState, type FormEvent, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import '../../../shared/i18n/domain-proof'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { MoreOptions } from '../../resources/ConfigureResourcePage'
import { cleanHostname } from '../lib/domain-state'
import { listDomainPages } from '../services/domain-page-api'
import { assignDomain } from '../services/domains-api'

/** Gives a name to an app, and goes to the page that says which DNS record it needs. */
export function DomainForm({ appId, children, cancel }: { appId: string; children?: ReactNode; cancel?: ReactNode }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [tls, setTls] = useState('auto')
  const [wrong, setWrong] = useState('')
  const [busy, setBusy] = useState(false)

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const hostname = cleanHostname(String(new FormData(event.currentTarget).get('hostname') ?? ''))
    if (!hostname) {
      setWrong(t('domains.badName'))
      return
    }
    setBusy(true)
    setWrong('')
    try {
      // The control plane moves the domain to the new app without a question.
      const used = (await listDomainPages()).find((item) => item.hostname === hostname && item.app_id !== appId)
      if (used) {
        setWrong(t('domains.used', { hostname, app: used.app_name }))
        setBusy(false)
        return
      }
      const made = await assignDomain({ workloadId: appId, hostname, tlsMode: tls === 'auto' ? '' : tls })
      navigate(`/domains/${made.id}`)
    } catch (cause) {
      setWrong(apiError(cause))
      setBusy(false)
    }
  }

  return (
    <form className="flex max-w-xl flex-col gap-6" onSubmit={(event) => void onSubmit(event)}>
      {children}
      <Field>
        <FieldLabel htmlFor="hostname">{t('infra.domain.kind')}</FieldLabel>
        <Input id="hostname" name="hostname" required autoComplete="off" autoCapitalize="none" spellCheck={false} placeholder="app.localhost" aria-invalid={wrong ? true : undefined} aria-describedby={wrong ? 'hostname-wrong' : 'hostname-help'} />
        <p id="hostname-help" className="text-sm text-fg-faint">{t('domains.nameHelp')}</p>
      </Field>
      {wrong ? <p id="hostname-wrong" role="alert" className="text-sm text-err">{wrong}</p> : null}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" size="lg" disabled={busy || !appId}>{t('app.domains.add')}</Button>
        {cancel}
      </div>
      <MoreOptions>
        <Field>
          <FieldLabel htmlFor="tls-mode">{t('domains.field.tlsMode')}</FieldLabel>
          <FormSelect
            id="tls-mode"
            value={tls}
            onValueChange={setTls}
            options={[
              { value: 'auto', label: t('domains.tls.auto') },
              { value: 'acme', label: t('domains.tls.acme') },
              { value: 'internal', label: t('domains.tls.internal') },
            ]}
          />
        </Field>
      </MoreOptions>
    </form>
  )
}
