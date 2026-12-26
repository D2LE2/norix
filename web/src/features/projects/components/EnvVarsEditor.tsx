import { useLocale } from '../../../shared/i18n'
import { useRef } from 'react'
import { Eye, Plus, Trash2, Upload } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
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
}

export function EnvVarsEditor({ idPrefix, rows, onChange, hint, onReveal, revealBusy, shown }: Props) {
  const { t } = useLocale()
  const fileRef = useRef<HTMLInputElement>(null)

  function updateRow(index: number, patch: Partial<EnvRow>) {
    onChange(rows.map((row, i) => (i === index ? { ...row, ...patch } : row)))
  }

  function removeRow(index: number) {
    onChange(rows.filter((_, i) => i !== index))
  }

  function addRow() {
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
    <div className="space-y-3">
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
          {rows.map((row, index) => (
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
          ))}
        </ul>
      )}
    </div>
  )
}
