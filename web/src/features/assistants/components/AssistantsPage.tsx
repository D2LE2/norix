import { useCallback, useState, type FormEvent } from 'react'
import { Bot, Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { PersonalAccessToken } from '../../../gen/v1/auth_pb'
import { useLocale } from '../../../shared/i18n'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { SecretText } from '../../../shared/ui/SecretText'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { Requests } from './Requests'
import { createPersonalAccessToken, isAssistant, listPersonalAccessTokens, revokePersonalAccessToken, type TokenScope } from '../../auth/services/auth-api'

/** AI assistants that use the panel through /mcp. Each one has its own token, and nothing else opens /mcp (#603). */
export function AssistantsPage() {
  const { t, locale, apiError } = useLocale()
  const [items, setItems] = useState<PersonalAccessToken[] | null>(null)
  const [error, setError] = useState('')
  const [connecting, setConnecting] = useState(false)
  const [removing, setRemoving] = useState<PersonalAccessToken | null>(null)

  const refresh = useCallback(async () => {
    try {
      setItems((await listPersonalAccessTokens()).filter((item) => isAssistant(item) && !item.revokedAt))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, 15_000)

  const day = (value: string) => new Date(value).toLocaleDateString(locale)
  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="nx-title">{t('nav.assistants')}</h1>
          <p className="text-sm text-fg-dim">{t('assistants.subtitle')}</p>
        </div>
        {items?.length ? <Button type="button" size="lg" onClick={() => setConnecting(true)}><Plus data-icon="inline-start" aria-hidden />{t('assistants.connect')}</Button> : null}
      </header>
      {error ? <ErrorState what={t('nav.assistants')} message={error} onRetry={() => void refresh()} /> : null}
      {!items ? (
        error ? null : <LoadingRows rows={3} columns={4} />
      ) : items.length ? (
        <div className="nx-card">
          <div className="nx-well nx-well--flush">
            <table className="nx-table nx-table--stack">
              <thead>
                <tr>
                  <th scope="col">{t('assistants.assistant')}</th>
                  <th scope="col">{t('access.can')}</th>
                  <th scope="col">{t('assistants.since')}</th>
                  <th scope="col">{t('access.lastUse')}</th>
                  <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
                </tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr key={item.id}>
                    <td className="nx-cell-primary">{item.name}</td>
                    <td data-label={t('access.can')}>{t(item.scopes.includes('*') ? 'assistants.change' : 'access.scope.read')}</td>
                    <td data-label={t('assistants.since')}>{day(item.createdAt)}</td>
                    <td data-label={t('access.lastUse')}>{item.lastUsedAt ? day(item.lastUsedAt) : t('access.never')}</td>
                    <td className="nx-cell-actions"><div className="flex justify-end"><Button type="button" size="sm" variant="ghost" onClick={() => setRemoving(item)}>{t('assistants.remove')}</Button></div></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ) : (
        <ResourceEmpty framed icon={<Bot />} title={t('assistants.empty')} description={t('assistants.emptyHint')} actionLabel={t('assistants.connect')} onAction={() => setConnecting(true)} />
      )}

      {items ? <Requests canChange={items.some((item) => item.scopes.includes('*'))} /> : null}

      <Dialog open={connecting} onOpenChange={setConnecting}>
        <DialogContent>
          <ConnectForm onClose={() => setConnecting(false)} onDone={refresh} />
        </DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={!!removing}
        onOpenChange={(open) => { if (!open) setRemoving(null) }}
        title={t('assistants.removeTitle', { name: removing?.name ?? '' })}
        description={t('assistants.removeBody')}
        actionLabel={t('assistants.remove')}
        onConfirm={() => revokePersonalAccessToken(removing?.id ?? '')}
        success={t('assistants.removed')}
        onDone={refresh}
      />
    </section>
  )
}

function ConnectForm({ onClose, onDone }: { onClose: () => void; onDone: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const [client, setClient] = useState('claude')
  const [scope, setScope] = useState<TokenScope>('read')
  const [token, setToken] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const clients = [{ value: 'claude', label: 'Claude Code' }, { value: 'other', label: t('assistants.other') }]

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      setToken((await createPersonalAccessToken(clients.find((item) => item.value === client)?.label ?? client, scope, '', true)).plaintext)
      void onDone()
    } catch (cause) {
      setError(apiError(cause))
    }
    setBusy(false)
  }

  if (token) {
    const url = `${window.location.origin}/mcp`
    const headers = { Authorization: `Bearer ${token}` }
    return (
      <div className="flex min-w-0 flex-col gap-6">
        <DialogHeader>
          <DialogTitle>{t('assistants.paste')}</DialogTitle>
          <DialogDescription>{t(client === 'claude' ? 'assistants.pasteTerminal' : 'assistants.pasteFile')} {t('assistants.once')}</DialogDescription>
        </DialogHeader>
        <SecretText
          testId="assistant-config"
          value={client === 'claude'
            ? `claude mcp add --transport http norix ${url} --header "Authorization: ${headers.Authorization}"`
            : JSON.stringify({ mcpServers: { norix: { type: 'http', url, headers } } }, null, 2)}
        />
        <DialogFooter><Button type="button" variant="outline" onClick={onClose}>{t('access.close')}</Button></DialogFooter>
      </div>
    )
  }
  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader><DialogTitle>{t('assistants.connect')}</DialogTitle><DialogDescription>{t('assistants.connectHint')}</DialogDescription></DialogHeader>
      <FormField label={t('assistants.assistant')}>
        {(field) => <FormSelect id={field.id} value={client} onValueChange={setClient} options={clients} />}
      </FormField>
      <FormField label={t('assistants.can')} help={t(scope === 'read' ? 'assistants.readHelp' : 'assistants.changeHelp')} error={error}>
        {(field) => <FormSelect id={field.id} value={scope} onValueChange={(value) => setScope(value as TokenScope)} options={[{ value: 'read', label: t('access.scope.read') }, { value: '*', label: t('assistants.change') }]} />}
      </FormField>
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('assistants.go')}</Button>
      </DialogFooter>
    </form>
  )
}
