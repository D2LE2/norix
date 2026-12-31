import '../../../shared/i18n/outside'
import { useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { SecretStore } from '../../../gen/v1/team_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { Options } from '../../outside/components/parts'
import { parseReference, writeReference } from '../lib/reference'

const NAME = /^[A-Za-z_][A-Za-z0-9_]*$/
const EXAMPLES = { name: 'API_URL', path: 'kv/app', awsPath: 'prod/db', key: 'DB_PASSWORD' }

/** A variable that somebody writes, or that comes from a store (#483). */
export function VariableForm({ stores, row, onClose, onDone }: {
  stores: SecretStore[]
  /** Without it, a new one. */
  row?: { key: string; value: string }
  onClose: () => void
  onDone: (row: { key: string; value: string }) => void
}) {
  const { t } = useLocale()
  const before = row ? parseReference(row.value) : null
  const [name, setName] = useState(row?.key ?? '')
  const [from, setFrom] = useState(before ? 'outside' : 'here')
  const [value, setValue] = useState('')
  const [reference, setReference] = useState(before ?? { store: stores[0]?.name ?? '', path: '', key: '' })
  const [wrong, setWrong] = useState<{ name?: string; path?: string }>({})
  const aws = stores.find((store) => store.name === reference.store)?.kind === 'aws'
  // The store of a variable can be gone, and somebody has to see which one it was.
  const names = [...new Set([...(before ? [before.store] : []), ...stores.map((store) => store.name)])]

  function submit(event: FormEvent) {
    event.preventDefault()
    // It is inside of the form of all the variables.
    event.stopPropagation()
    const next = { store: reference.store, path: reference.path.trim(), key: reference.key.trim() }
    const text = writeReference(next)
    const found = {
      name: NAME.test(name.trim()) ? undefined : t('databases.connect.badName'),
      path: from === 'here' ? undefined : !aws && !next.path.includes('/') ? t('secrets.var.badPath') : parseReference(text) ? undefined : t('secrets.var.badText'),
    }
    setWrong(found)
    if (found.name || found.path) return
    onDone({ key: name.trim(), value: from === 'here' ? value : text })
  }

  return (
    <form className="flex min-w-0 flex-col gap-6" noValidate onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{row ? t('secrets.var.change', { name: row.key }) : t('secrets.var.add')}</DialogTitle>
        <DialogDescription>{t('secrets.var.saveHint')}</DialogDescription>
      </DialogHeader>
      {row ? null : (
        <FormField label={t('secrets.var.name')} error={wrong.name}>
          {(field) => <Input {...field} className="font-mono" autoComplete="off" spellCheck={false} placeholder={EXAMPLES.name} value={name} onChange={(event) => setName(event.target.value)} />}
        </FormField>
      )}
      <Options name="from" title={t('secrets.var.from')} value={from} onChange={setFrom} options={[{ value: 'here', label: t('secrets.var.here') }, { value: 'outside', label: t('secrets.var.outside') }]} />
      {from === 'here' ? (
        <FormField label={t('secrets.var.value')}>
          {(field) => <PasswordInput {...field} autoComplete="new-password" value={value} onChange={(event) => setValue(event.target.value)} />}
        </FormField>
      ) : (
        <>
          <FormField label={t('secrets.store')}>
            {(field) => <FormSelect id={field.id} className="w-full" value={reference.store} onValueChange={(store) => setReference({ ...reference, store })} options={names.map((store) => ({ value: store, label: store }))} />}
          </FormField>
          <div className="grid gap-4 sm:grid-cols-2">
            <FormField label={t(aws ? 'secrets.var.awsPath' : 'secrets.var.path')} error={wrong.path}>
              {(field) => <Input {...field} className="font-mono" autoComplete="off" spellCheck={false} placeholder={aws ? EXAMPLES.awsPath : EXAMPLES.path} value={reference.path} onChange={(event) => setReference({ ...reference, path: event.target.value })} />}
            </FormField>
            <FormField label={t(aws ? 'secrets.var.keyOptional' : 'secrets.var.key')}>
              {(field) => <Input {...field} className="font-mono" autoComplete="off" spellCheck={false} placeholder={EXAMPLES.key} value={reference.key} onChange={(event) => setReference({ ...reference, key: event.target.value })} />}
            </FormField>
          </div>
        </>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={from === 'outside' && (!reference.path.trim() || (!aws && !reference.key.trim()))}>{t('secrets.var.use')}</Button>
      </DialogFooter>
    </form>
  )
}
