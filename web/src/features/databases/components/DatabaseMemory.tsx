import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import type { ManagedDatabase } from '../../../gen/v1/database_pb'
import { useLocale } from '../../../shared/i18n'
import '../../../shared/i18n/usage'
import { changes } from '../../../shared/lib/changes'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LoadingRows } from '../../../shared/ui/States'
import { opsFetch } from '../../ops/services/ops-api'
import { bytes, databaseSizes, firstDatabaseSize, fitsIn, megabytes, type Usage } from '../../usage/lib'
import { setManagedDatabaseMemory } from '../services/databases-api'

/** The most memory that a database can use (#832). `head` is for a dialog, and gets what it uses now. */
export function DatabaseMemory({ database, head, mayChange = true, onClose, onDone }: {
  database: ManagedDatabase
  head?: (used: string) => ReactNode
  mayChange?: boolean
  onClose?: () => void
  onDone: () => void
}) {
  const { t, locale, apiError } = useLocale()
  const [usage, setUsage] = useState<Usage | 'none' | null>(null)
  const [chosen, setChosen] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    let gone = false
    // Without what it uses, the panel still refuses a limit that is too low.
    opsFetch<Usage>(`/databases/${database.id}/usage`).then((found) => { if (!gone) setUsage(found) }, () => { if (!gone) setUsage('none') })
    return () => { gone = true }
  }, [database.id])

  if (!usage) return <LoadingRows rows={2} />
  const { now = null, room = null, old_node: old = null } = usage === 'none' ? {} : usage
  const limit = Number(database.memoryLimitMb)
  const used = now?.memory ?? 0
  // In a dialog somebody wants a limit, or more of it.
  const size = chosen ?? (head ? firstDatabaseSize(limit, used) : limit)
  if (old) {
    return (
      <>
        {head?.('')}
        <p className="text-sm text-fg-dim">{t('usage.oldLimit', { node: old.name })} <Link className="underline underline-offset-4" to={`/nodes/${old.id}`}>{t('usage.seeNode', { node: old.name })}</Link></p>
      </>
    )
  }

  async function onSubmit(event: FormEvent) {
    event.preventDefault()
    if (!fitsIn(size, used)) {
      setError(t('usage.tooLittle', { used: bytes(used, locale) }))
      return
    }
    setBusy(true)
    setError('')
    try {
      await setManagedDatabaseMemory(database.id, size)
      toast.success(t('usage.limitSaved'))
      changes.emit()
      onDone()
    } catch (cause) {
      setError(apiError(cause))
    }
    setBusy(false)
  }

  return (
    <form className="flex flex-col gap-6" onSubmit={(event) => void onSubmit(event)}>
      {head?.(now ? bytes(used, locale) : '')}
      <FormField label={t('usage.raiseField')} error={error} help={room ? t('usage.room', { node: room.node, free: megabytes(room.free_mb, locale) }) : undefined}>
        {(field) => <DatabaseMemorySelect {...field} value={size} current={limit} disabled={busy || !mayChange} onChange={setChosen} />}
      </FormField>
      <div className="flex flex-wrap justify-end gap-2">
        {onClose ? <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button> : null}
        <Button type="submit" disabled={busy || !mayChange || !head && size === limit}>{t('access.save')}</Button>
      </div>
    </form>
  )
}

export function DatabaseMemorySelect({ value, current = 0, onChange, ...field }: { id: string; value: number; current?: number; onChange: (mb: number) => void; disabled?: boolean }) {
  const { t, locale } = useLocale()
  return (
    <FormSelect
      {...field}
      className="w-full"
      value={String(value)}
      onValueChange={(mb) => onChange(Number(mb))}
      options={databaseSizes(current).map((mb) => ({ value: String(mb), label: mb ? megabytes(mb, locale) : t('usage.none') }))}
    />
  )
}
