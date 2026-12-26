import { Plus, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { create } from '@bufbuild/protobuf'
import { VolumeMountSchema, type VolumeMount } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'

export type VolumeRow = { name: string; mountPath: string; readOnly?: boolean }

export function volumeMountsToRows(mounts: VolumeMount[] | undefined): VolumeRow[] {
  return (mounts ?? []).map((m) => ({ name: m.name, mountPath: m.mountPath, readOnly: m.readOnly }))
}

/** Call it on submit, not while typing: a new row is empty (#583). Throws `incomplete` for a row with only one value. */
export function volumeRowsToMounts(rows: VolumeRow[], incomplete: string): VolumeMount[] {
  return rows
    .map((r) => ({ name: r.name.trim(), mountPath: r.mountPath.trim(), readOnly: Boolean(r.readOnly) }))
    .filter((r) => r.name || r.mountPath)
    .map((r) => {
      if (!r.name || !r.mountPath) throw new Error(incomplete)
      return create(VolumeMountSchema, r)
    })
}

type Props = {
  idPrefix: string
  rows: VolumeRow[]
  onChange: (rows: VolumeRow[]) => void
  disabled?: boolean
}

/** Interactive volume mount rows (#224). The parent keeps the rows as they are typed. */
export function VolumeMountsEditor({ idPrefix, rows, onChange, disabled }: Props) {
  const { t } = useLocale()
  function update(index: number, patch: Partial<VolumeRow>) {
    onChange(rows.map((row, i) => (i === index ? { ...row, ...patch } : row)))
  }

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between gap-2">
        <Label>{t('appDetail.field.volumes')}</Label>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={disabled}
          onClick={() => onChange([...rows, { name: '', mountPath: '' }])}
        >
          <Plus data-icon="inline-start" /> {t('volumes.add')}
        </Button>
      </div>
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('volumes.none')}
        </p>
      ) : (
        <ul className="space-y-2">
          {rows.map((row, index) => (
            <li key={`${idPrefix}-${index}`} className="flex items-center gap-2">
              <Input
                className="font-mono"
                placeholder={t('volumes.name')}
                value={row.name}
                disabled={disabled}
                aria-label={`${t('volumes.name')} ${index + 1}`}
                onChange={(e) => update(index, { name: e.target.value })}
              />
              <Input
                className="font-mono"
                placeholder="/data"
                value={row.mountPath}
                disabled={disabled}
                aria-label={`${t('volumes.path')} ${index + 1}`}
                onChange={(e) => update(index, { mountPath: e.target.value })}
              />
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                disabled={disabled}
                aria-label={`${t('volumes.remove')} ${row.name || index + 1}`}
                onClick={() => onChange(rows.filter((_, i) => i !== index))}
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
