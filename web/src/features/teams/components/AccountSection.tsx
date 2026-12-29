import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { KeyRound, Plus } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { PersonalAccessToken } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { SecretText } from '../../../shared/ui/SecretText'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { createPersonalAccessToken, isAssistant, listPersonalAccessTokens, revokePersonalAccessToken, type TokenScope } from '../../auth/services/auth-api'
import { getPeople, type Person } from '../services/people-api'
import { enableTOTP, verifyTOTP } from '../services/teams-api'

const DAY = 24 * 60 * 60 * 1000

/** What is only of the person who signed in: the second step and the access tokens. */
export function AccountSection() {
  const { t, locale, apiError } = useLocale()
  const [me, setMe] = useState<Person | null>(null)
  const [tokens, setTokens] = useState<PersonalAccessToken[] | null>(null)
  const [error, setError] = useState('')
  const [dialog, setDialog] = useState<'' | 'two-step' | 'token'>('')
  const [revoking, setRevoking] = useState<PersonalAccessToken | null>(null)

  const refresh = useCallback(async () => {
    try {
      const [found, items] = await Promise.all([getPeople(), listPersonalAccessTokens()])
      setMe(found.people.find((person) => person.id === found.me) ?? null)
      setTokens(items.filter((item) => !item.revokedAt && !isAssistant(item)))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

  useEffect(() => {
    const first = window.setTimeout(() => void refresh())
    return () => window.clearTimeout(first)
  }, [refresh])

  const close = () => setDialog('')
  const day = (value: string) => new Date(value).toLocaleDateString(locale)
  if (!tokens) return error ? <ErrorState what={t('access.account')} message={error} onRetry={() => void refresh()} /> : <LoadingRows rows={3} />

  return (
    <>
      {error ? <ErrorState what={t('access.account')} message={error} onRetry={() => void refresh()} /> : null}
      <LayerCard title={t('access.twoStep')} description={t(me?.sso ? 'access.twoStepCompany' : 'access.twoStepHint')}>
        {me?.sso ? <p className="text-sm text-fg-dim">{me.email}</p> : (
          <div className="flex flex-wrap items-center justify-between gap-3">
            <StatusBadge status={me?.two_step ? 'ok' : 'off'} label={t(me?.two_step ? 'access.on' : 'access.off')} />
            <Button type="button" variant={me?.two_step ? 'outline' : 'default'} onClick={() => setDialog('two-step')}>{t(me?.two_step ? 'access.changePhone' : 'access.turnOn')}</Button>
          </div>
        )}
      </LayerCard>

      <LayerCard
        flush={tokens.length > 0}
        title={t('teams.section.pat')}
        description={t('access.tokensHint')}
        actions={tokens.length ? <Button type="button" onClick={() => setDialog('token')}><Plus data-icon="inline-start" aria-hidden />{t('teams.patCreate')}</Button> : null}
      >
        {tokens.length ? (
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('teams.patName')}</th>
                <th scope="col">{t('access.can')}</th>
                <th scope="col">{t('access.lastUse')}</th>
                <th scope="col">{t('access.expires')}</th>
                <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {tokens.map((item) => (
                <tr key={item.id}>
                  <td className="nx-cell-primary [overflow-wrap:anywhere]">{item.name}<span className="nx-mono block text-sm font-normal text-fg-dim">{item.tokenPrefix}…</span></td>
                  <td data-label={t('access.can')}>{t(item.scopes.includes('*') ? 'access.scope.all' : 'access.scope.read')}</td>
                  <td data-label={t('access.lastUse')}>{item.lastUsedAt ? day(item.lastUsedAt) : t('access.never')}</td>
                  <td data-label={t('access.expires')}>{!item.expiresAt ? t('access.never') : new Date(item.expiresAt) < new Date() ? <StatusBadge status="failed" label={t('access.expired')} /> : day(item.expiresAt)}</td>
                  <td className="nx-cell-actions"><div className="flex justify-end"><Button type="button" size="sm" variant="ghost" onClick={() => setRevoking(item)}>{t('teams.patRevoke')}</Button></div></td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <ResourceEmpty icon={<KeyRound />} title={t('teams.patEmpty')} description={t('teams.patEmptyDesc')} actionLabel={t('teams.patCreate')} onAction={() => setDialog('token')} />
        )}
      </LayerCard>

      <Dialog open={!!dialog} onOpenChange={(open) => { if (!open) close() }}>
        <DialogContent>
          {dialog === 'two-step' ? <TwoStepForm active={!!me?.two_step} onClose={close} onDone={refresh} /> : null}
          {dialog === 'token' ? <TokenForm onClose={close} onDone={refresh} /> : null}
        </DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={!!revoking}
        onOpenChange={(open) => { if (!open) setRevoking(null) }}
        title={t('teams.patRevokeTitle')}
        description={t('teams.patRevokeConfirm', { name: revoking?.name ?? '' })}
        actionLabel={t('teams.patRevoke')}
        onConfirm={() => revokePersonalAccessToken(revoking?.id ?? '')}
        success={t('teams.patRevoked')}
        onDone={refresh}
      />
    </>
  )
}

/** With the second step already on, the server asks for a code of the old phone before it gives a new key. */
function TwoStepForm({ active, onClose, onDone }: { active: boolean; onClose: () => void; onDone: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [key, setKey] = useState<{ secret: string; url: string } | null>(null)
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      if (!key) {
        const answer = await enableTOTP(code.trim())
        setKey({ secret: answer.secret, url: answer.otpauthUrl })
        setCode('')
      } else {
        await verifyTOTP(code.trim())
        toast.success(t('teams.totpVerified'))
        onClose()
        void onDone()
      }
    } catch (cause) {
      setError(apiError(cause))
    }
    setBusy(false)
  }

  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t(active ? 'access.changePhone' : 'access.twoStep')}</DialogTitle>
        <DialogDescription>{t(key ? 'access.addKey' : active ? 'access.oldCode' : 'access.needApp')}</DialogDescription>
      </DialogHeader>
      {key ? (
        <>
          <SecretText value={key.secret} testId="two-step-key" />
          <a href={key.url} className="text-sm font-medium underline sm:hidden">{t('access.openApp')}</a>
        </>
      ) : null}
      {key || active ? (
        <FormField label={t(key ? 'access.newCode' : 'access.code')} error={error}>
          {(field) => <Input {...field} required inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={code} onChange={(event) => setCode(event.target.value)} />}
        </FormField>
      ) : error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t(key ? 'access.turnOn' : 'access.next')}</Button>
      </DialogFooter>
    </form>
  )
}

function TokenForm({ onClose, onDone }: { onClose: () => void; onDone: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [name, setName] = useState('')
  const [scope, setScope] = useState<TokenScope>('read')
  const [days, setDays] = useState('90')
  const [token, setToken] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const expiresAt = days === 'never' ? '' : new Date(Date.now() + Number(days) * DAY).toISOString()
      setToken((await createPersonalAccessToken(name.trim(), scope, expiresAt)).plaintext)
      void onDone()
    } catch (cause) {
      setError(apiError(cause))
    }
    setBusy(false)
  }

  if (token) {
    return (
      <div className="flex min-w-0 flex-col gap-6">
        <DialogHeader><DialogTitle>{t('access.tokenReady')}</DialogTitle><DialogDescription>{t('teams.patCreatedOnce')}</DialogDescription></DialogHeader>
        <SecretText value={token} testId="new-token" />
        <DialogFooter><Button type="button" variant="outline" onClick={onClose}>{t('access.close')}</Button></DialogFooter>
      </div>
    )
  }
  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader><DialogTitle>{t('teams.patCreate')}</DialogTitle><DialogDescription>{t('access.tokenPower')}</DialogDescription></DialogHeader>
      <FormField label={t('teams.patName')} help={t('access.tokenName')} error={error}>
        {(field) => <Input {...field} required autoFocus autoComplete="off" maxLength={100} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      <FormField label={t('access.can')} help={t(scope === 'read' ? 'access.scope.readHelp' : 'access.scope.allHelp')}>
        {(field) => (
          <FormSelect id={field.id} value={scope} onValueChange={(value) => setScope(value as TokenScope)} options={[{ value: 'read', label: t('access.scope.read') }, { value: '*', label: t('access.scope.all') }]} />
        )}
      </FormField>
      <FormField label={t('access.expires')}>
        {(field) => (
          <FormSelect id={field.id} value={days} onValueChange={setDays} options={[...['30', '90', '365'].map((n) => ({ value: n, label: t('access.inDays', { n }) })), { value: 'never', label: t('access.never') }]} />
        )}
      </FormField>
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy || !name.trim()}>{t('teams.patCreate')}</Button>
      </DialogFooter>
    </form>
  )
}
