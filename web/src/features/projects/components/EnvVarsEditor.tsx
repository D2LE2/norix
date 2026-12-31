import { useLocale } from '../../../shared/i18n'
import { useRef, useState } from 'react'
import { Eye, KeyRound, Plus, Trash2, Upload } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { SecretStore } from '../../../gen/v1/team_pb'
import { VariableForm } from '../../secrets/components/VariableForm'
import { parseReference, showReference } from '../../secrets/lib/reference'
import { parseDotEnv } from '../lib/parse-dotenv'

/** Must match control-plane `db.EnvVarMaskedPlaceholder` (#8). */
export const ENV_MASK = '********'

export type EnvRow = { key: string; value: string }

export function envMapToRows(env: Record<string, string> | undefined): EnvRow[] {
  if (!env) return []
  return Object.entries(env).map(([key, value]) => ({ key, value }))
}

export function envRowsToMap(rows: EnvRow[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const row of rows) {
    const key = row.key.trim()
    if (!key) continue
    out[key] = row.value
  }
  return out
}

type Props = {
  idPrefix: string
  rows: EnvRow[]
  onChange: (rows: EnvRow[]) => void
  /** Create forms: empty values OK. Edit: leave mask to keep previous secret. */
  hint?: string
  onReveal?: () => void
  revealBusy?: boolean
  /** The values can be read on the screen. */
  shown?: boolean
  /** The stores of outside that these variables can use (#483). */
  stores?: SecretStore[]
}

export function EnvVarsEditor({ idPrefix, rows, onChange, hint, onReveal, revealBusy, shown, stores = [] }: Props) {
  const { t } = useLocale()
  const fileRef = useRef<HTMLInputElement>(null)
  /** The row of the window: a number, or a new one. */
  const [editing, setEditing] = useState<number | 'new' | null>(null)

  function updateRow(index: number, patch: Partial<EnvRow>) {
    onChange(rows.map((row, i) => (i === index ? { ...row, ...patch } : row)))
  }

  function removeRow(index: number) {
    onChange(rows.filter((_, i) => i !== index))
  }

  function addRow() {
    if (stores.length) return setEditing('new')
    onChange([...rows, { key: '', value: '' }])
  }

  function importDotEnv(file: File) {
    void file.text().then((text) => {
      const parsed = parseDotEnv(text)
      const merged = { ...envRowsToMap(rows), ...parsed }
      onChange(envMapToRows(merged))
    })
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <strong className="text-sm">{t('envVars.title')}</strong>
        <div className="flex flex-wrap items-center gap-1">
          <Button type="button" variant="ghost" size="sm" onClick={() => fileRef.current?.click()}>
            <Upload data-icon="inline-start" /> {t('envVars.import')}
          </Button>
          {onReveal ? (
            <Button type="button" variant="ghost" size="sm" disabled={revealBusy} onClick={() => onReveal()}>
              <Eye data-icon="inline-start" /> {revealBusy ? t('envVars.revealing') : t('envVars.reveal')}
            </Button>
          ) : null}
          <Button type="button" variant="ghost" size="sm" onClick={addRow}>
            <Plus data-icon="inline-start" /> {t('ui.add')}
          </Button>
        </div>
      </div>
      <input
        ref={fileRef}
        type="file"
        accept=".env,text/plain"
        hidden
        onChange={(e) => {
          const file = e.target.files?.[0]
          if (file) importDotEnv(file)
          e.target.value = ''
        }}
      />
      {hint ? <p className="text-sm text-muted-foreground">{hint}</p> : null}
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('envVars.empty')}
        </p>
      ) : (
        <ul className="space-y-2">
          {rows.map((row, index) => {
            const reference = parseReference(row.value)
            if (reference) return (
              <li key={`${idPrefix}-${index}`} className="flex flex-wrap items-center gap-x-2 rounded-lg border border-[var(--nx-divider)] py-1 pr-1 pl-3">
                <span className="nx-mono flex min-w-[min(10rem,100%)] flex-1 flex-col gap-x-2 text-sm [overflow-wrap:anywhere] sm:flex-row">
                  <span className="min-w-0 sm:flex-1">{row.key}</span>
                  <span className="flex min-w-0 items-center gap-2 text-fg-dim sm:flex-1"><KeyRound className="size-4 shrink-0" aria-hidden />{showReference(reference)}</span>
                </span>
                <Button type="button" variant="ghost" size="sm" aria-label={t('secrets.var.change', { name: row.key })} onClick={() => setEditing(index)}>{t('network.change')}</Button>
                <Button type="button" variant="ghost" size="icon-sm" aria-label={t('envVars.remove', { name: row.key })} onClick={() => removeRow(index)}><Trash2 /></Button>
              </li>
            )
            return (
            <li key={`${idPrefix}-${index}`} className="flex items-center gap-2">
              <label className="sr-only" htmlFor={`${idPrefix}-key-${index}`}>
                {t('envVars.name')}
              </label>
              <Input
                id={`${idPrefix}-key-${index}`}
                className="font-mono"
                placeholder="KEY"
                value={row.key}
                autoComplete="off"
                onChange={(e) => updateRow(index, { key: e.target.value })}
              />
              <label className="sr-only" htmlFor={`${idPrefix}-val-${index}`}>
                {t('envVars.value')}
              </label>
              <Input
                id={`${idPrefix}-val-${index}`}
                className="font-mono"
                type={shown ? 'text' : 'password'}
                placeholder="value"
                value={row.value}
                autoComplete="new-password"
                onChange={(e) => updateRow(index, { value: e.target.value })}
                onFocus={(e) => {
                  if (row.value === ENV_MASK) e.target.select()
                }}
              />
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={t('envVars.remove', { name: row.key || 'row' })}
                onClick={() => removeRow(index)}
              >
                <Trash2 />
              </Button>
            </li>
            )
          })}
        </ul>
      )}
      <Dialog open={editing !== null} onOpenChange={(open) => { if (!open) setEditing(null) }}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          {editing === null ? null : (
            <VariableForm
              stores={stores}
              row={editing === 'new' ? undefined : rows[editing]}
              onClose={() => setEditing(null)}
              onDone={(row) => {
                // A name that is already there gets the new value.
                const index = editing === 'new' ? rows.findIndex((item) => item.key === row.key) : editing
                onChange(index < 0 ? [...rows, row] : rows.map((item, i) => (i === index ? row : item)))
                setEditing(null)
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}
