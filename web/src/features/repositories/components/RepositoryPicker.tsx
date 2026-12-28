import { useEffect, useState } from 'react'
import { Lock } from 'lucide-react'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'
import { plain } from '../../../shared/lib/format'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LoadingRows } from '../../../shared/ui/States'
import { listBranches, listRepositories, PROVIDER_NAMES, siteOf, type Connection, type Repository } from '../services/git-api'

export type Picked = { connection: Connection; repository: Repository; branch: string }

const SHOWN = 50

/** A repository of a connected account, and its branch. */
export function RepositoryPicker({ connections, value, onChange, disabled }: { connections: Connection[]; value: Picked | null; onChange: (value: Picked | null) => void; disabled?: boolean }) {
  const { t, apiError } = useLocale()
  const [connection, setConnection] = useState(connections[0])
  const [list, setList] = useState<Repository[] | null>(null)
  const [branches, setBranches] = useState<string[]>([])
  const [query, setQuery] = useState('')
  const [error, setError] = useState('')
  const chosen = value?.repository

  useEffect(() => {
    let cancelled = false
    listRepositories(connection.id).then(
      (found) => { if (!cancelled) setList(found.repositories) },
      (cause) => { if (!cancelled) setError(apiError(cause)) },
    )
    return () => { cancelled = true }
  }, [connection, apiError])

  const chosenId = chosen?.id
  useEffect(() => {
    if (!chosenId) return
    let cancelled = false
    listBranches(connection.id, chosenId).then(
      (found) => { if (!cancelled) setBranches(found) },
      (cause) => { if (!cancelled) setError(apiError(cause)) },
    )
    return () => { cancelled = true }
  }, [connection, chosenId, apiError])

  function choose(repository: Repository) {
    setError('')
    setBranches(repository.default_branch ? [repository.default_branch] : [])
    onChange({ connection, repository, branch: repository.default_branch || 'main' })
  }

  const found = (list ?? []).filter((item) => plain(item.name).includes(plain(query.trim())))
  return (
    <>
      {connections.length > 1 ? (
        <Field>
          <FieldLabel htmlFor="git-account">{t('repositories.account')}</FieldLabel>
          <FormSelect
            id="git-account"
            disabled={disabled}
            value={connection.id}
            onValueChange={(id) => {
              setConnection(connections.find((item) => item.id === id) ?? connection)
              setList(null)
              setError('')
              onChange(null)
            }}
            options={connections.map((item) => ({ value: item.id, label: `${item.account} · ${item.provider === 'github' ? PROVIDER_NAMES.github : siteOf(item)}` }))}
          />
        </Field>
      ) : null}
      <fieldset className="min-w-0" disabled={disabled}>
        <legend className="mb-2 text-sm font-medium">{t('repositories.one')}</legend>
        {error ? <p role="alert" className="mb-2 text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
        {!list ? (error ? null : <LoadingRows rows={3} />) : (
          <>
            {list.length > 8 ? <Input type="search" className="mb-2" aria-label={t('repositories.search')} placeholder={t('repositories.search')} value={query} onChange={(event) => setQuery(event.target.value)} /> : null}
            <div className="max-h-72 overflow-y-auto rounded-lg border border-[var(--nx-control-border)]">
              {found.slice(0, SHOWN).map((item) => (
                <label key={item.id} className="flex cursor-pointer items-center gap-3 border-b border-[var(--nx-divider)] px-3 py-2.5 text-sm last:border-b-0 hover:bg-hover has-checked:bg-hover has-focus-visible:outline-2 has-focus-visible:-outline-offset-2 has-focus-visible:outline-[var(--nx-brand)]">
                  <input type="radio" name="repository" checked={chosen?.id === item.id} onChange={() => choose(item)} className="size-4 shrink-0 accent-[var(--nx-brand)]" />
                  <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{item.name}</span>
                  {item.private ? <span className="inline-flex shrink-0 items-center gap-1 text-xs text-fg-dim"><Lock className="size-3.5" aria-hidden />{t('repositories.private')}</span> : null}
                </label>
              ))}
              {found.length ? null : <p className="px-3 py-4 text-sm text-fg-dim">{t(list.length ? 'repositories.noMatch' : 'repositories.none')}</p>}
            </div>
            {found.length > SHOWN ? <p className="mt-1 text-sm text-fg-dim">{t('repositories.more', { count: found.length - SHOWN })}</p> : null}
          </>
        )}
      </fieldset>
      {value ? (
        <Field>
          <FieldLabel htmlFor="git-branch">{t('repositories.branch')}</FieldLabel>
          <FormSelect id="git-branch" disabled={disabled} value={value.branch} onValueChange={(branch) => onChange({ ...value, branch })} options={(branches.length ? branches : [value.branch]).map((name) => ({ value: name, label: name }))} />
        </Field>
      ) : null}
    </>
  )
}
