import { useCallback, useEffect, useMemo, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  deleteWorkloadVariableRef,
  listSharedVariableCatalog,
  listWorkloadVariableRefs,
  upsertWorkloadVariableRef,
  type SharedVariableCatalogItem,
  type WorkloadVariableRefItem,
} from '../services/projects-api'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
type Props = {
  workloadId: string
}

export function WorkloadSharedRefsPanel({ workloadId }: Props) {
  const [refs, setRefs] = useState<WorkloadVariableRefItem[]>([])
  const [catalog, setCatalog] = useState<SharedVariableCatalogItem[]>([])
  const [loading, setLoading] = useState(true)
  const { t } = useLocale()
  const [removeTarget, setRemoveTarget] = useState<WorkloadVariableRefItem | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [pick, setPick] = useState('')
  const [alias, setAlias] = useState('')

  const refresh = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const [refItems, catalogItems] = await Promise.all([
        listWorkloadVariableRefs(workloadId),
        listSharedVariableCatalog(workloadId),
      ])
      setRefs(refItems)
      setCatalog(catalogItems)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }, [workloadId])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const options = useMemo(
    () =>
      catalog.map((item) => ({
        value: `${item.storeId}::${item.key}`,
        label: `${item.scopeType}/${item.scopeName}: ${item.key}${item.isSecret ? ' (secret)' : ''}`,
      })),
    [catalog],
  )

  async function onAttach() {
    if (!pick) return
    const [storeId, ...rest] = pick.split('::')
    const entryKey = rest.join('::')
    if (!storeId || !entryKey) return
    setBusy(true)
    setError('')
    try {
      await upsertWorkloadVariableRef(workloadId, storeId, entryKey, alias.trim())
      setPick('')
      setAlias('')
      await refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }


  return (
    <div className="flex flex-col gap-3 rounded-lg border border-border/70 p-3">
      <div>
        <h3 className="text-sm font-medium">{t('sharedRefs.title')}</h3>
        <p className="text-xs text-muted-foreground">
          {t('sharedRefs.desc')}
        </p>
      </div>
      {error ? <p className="text-sm text-destructive">{error}</p> : null}
      {loading ? (
        <p className="text-sm text-muted-foreground">{t('ui.loading')}</p>
      ) : refs.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('sharedRefs.none')}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {refs.map((ref) => (
            <li key={ref.id} className="flex flex-wrap items-center justify-between gap-2 text-sm">
              <span className="font-mono">
                {ref.scopeType}:{ref.entryKey}
                {ref.alias ? ` → ${ref.alias}` : ''}
                {ref.isSecret ? t('sharedRefs.secret') : ''}
              </span>
              <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => setRemoveTarget(ref)}>
                {t('ui.remove')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <div className="flex flex-col gap-2 sm:flex-row sm:items-end">
        <div className="min-w-0 flex-1">
          <select
            id="shared-ref-pick"
            className="h-10 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm"
            aria-label={t('sharedRefs.choose')}
            value={pick}
            onChange={(e) => setPick(e.target.value)}
            disabled={busy || options.length === 0}
          >
            <option value="">{options.length ? t('sharedRefs.choose') : t('sharedRefs.empty')}</option>
            {options.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </select>
        </div>
        <Input
          className="sm:max-w-[10rem]"
          aria-label={t('sharedRefs.alias')}
          placeholder={t('sharedRefs.alias')}
          value={alias}
          onChange={(e) => setAlias(e.target.value)}
          disabled={busy}
        />
        <Button type="button" size="sm" disabled={busy || !pick} onClick={() => void onAttach()}>
          {t('sharedRefs.add')}
        </Button>
      </div>
      <ConfirmDestructiveDialog
        open={removeTarget !== null}
        onOpenChange={(open) => { if (!open) setRemoveTarget(null) }}
        title={t('destroy.refTitle')}
        description={t('destroy.refBody', { name: removeTarget?.entryKey ?? '' })}
        actionLabel={t('destroy.refAction')}
        onConfirm={async () => { if (removeTarget) await deleteWorkloadVariableRef(workloadId, removeTarget.storeId, removeTarget.entryKey) }}
        success={t('destroy.ref')}
        onDone={refresh}
      />
    </div>
  )
}
