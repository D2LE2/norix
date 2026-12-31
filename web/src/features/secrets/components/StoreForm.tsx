import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { SecretStore } from '../../../gen/v1/team_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { Options } from '../../outside/components/parts'
import { connectStore, type StoreAccess } from '../services/secrets-api'

const EXAMPLES: StoreAccess = { address: 'https://vault.example.com:8200', jwtRole: 'norix', region: 'eu-west-1', accessKeyId: 'AKIA…' }
/** The one of `norix secrets vault` too. */
const AUDIENCE = 'vault'

export function StoreForm({ stores, onClose, onDone }: { stores: SecretStore[]; onClose: () => void; onDone: (name: string) => void }) {
  const { t, apiError } = useLocale()
  const [kind, setKind] = useState('vault')
  const [enter, setEnter] = useState('role')
  const [name, setName] = useState('')
  const [access, setAccess] = useState<StoreAccess>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  /** A store with the same name is changed, not repeated. */
  const old = stores.find((store) => store.name === name.trim())
  const fields: (keyof StoreAccess)[] = kind === 'aws' ? ['region', 'accessKeyId', 'secretAccessKey'] : enter === 'role' ? ['address', 'roleId', 'secretId'] : ['address', 'jwtRole']

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const sent = Object.fromEntries(fields.map((field) => [field, access[field]?.trim()]))
      await connectStore(name.trim(), kind, old?.projectId ?? '', { ...sent, ...(sent.jwtRole ? { jwtAudience: AUDIENCE } : {}) })
      toast.success(t('secrets.connected', { name: name.trim() }))
      onDone(name.trim())
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }
  const field = (key: keyof StoreAccess, label: MessageKey, { secret = false, help }: { secret?: boolean; help?: MessageKey } = {}) => (
    <FormField label={t(label)} help={help ? t(help) : undefined}>
      {(props) => {
        const shared = { ...props, required: true, autoComplete: 'off', disabled: busy, value: access[key] ?? '', onChange: (event: { target: { value: string } }) => setAccess({ ...access, [key]: event.target.value }) }
        return secret ? <PasswordInput {...shared} /> : <Input {...shared} type={key === 'address' ? 'url' : 'text'} spellCheck={false} placeholder={EXAMPLES[key]} />
      }}
    </FormField>
  )

  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('secrets.connect')}</DialogTitle>
        <DialogDescription>{t('secrets.connectHint')}</DialogDescription>
      </DialogHeader>
      <Options name="kind" title={t('outside.kind')} value={kind} onChange={setKind} disabled={busy} options={[{ value: 'vault', label: t('secrets.kind.vault') }, { value: 'aws', label: t('secrets.kind.aws') }]} />
      <FormField label={t('ui.name')} help={t('secrets.nameHelp')}>
        {(props) => <Input {...props} required maxLength={40} autoComplete="off" spellCheck={false} placeholder={kind} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      {old ? <p role="status" className="text-sm text-warn-text">{t('secrets.replaces', { name: old.name })}</p> : null}
      {kind === 'vault' ? (
        <>
          {field('address', 'secrets.address')}
          <Options name="enter" title={t('secrets.enterWith')} value={enter} onChange={setEnter} disabled={busy} options={[{ value: 'role', label: t('secrets.appRole') }, { value: 'identity', label: t('secrets.identity') }]} />
          {enter === 'role' ? <div className="grid gap-4 sm:grid-cols-2">{field('roleId', 'secrets.roleId')}{field('secretId', 'secrets.secretId', { secret: true })}</div> : field('jwtRole', 'secrets.jwtRole', { help: 'secrets.jwtHelp' })}
        </>
      ) : (
        <>
          {field('region', 'secrets.region')}
          <div className="grid gap-4 sm:grid-cols-2">{field('accessKeyId', 'secrets.accessKey')}{field('secretAccessKey', 'secrets.secretKey', { secret: true })}</div>
        </>
      )}
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t(old ? 'secrets.goReplace' : 'secrets.go')}</Button>
      </DialogFooter>
    </form>
  )
}
