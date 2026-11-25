import { Plus, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { create } from '@bufbuild/protobuf'
import { VolumeMountSchema, type VolumeMount } from '../../../gen/v1/workload_pb'
import { parseVolumeMountsJson } from '../services/projects-api'

export type VolumeRow = { name: string; mountPath: string }

export function volumeMountsToRows(mounts: VolumeMount[] | undefined): VolumeRow[] {
  if (!mounts?.length) return []
  return mounts.map((m) => ({ name: m.name || '', mountPath: m.mountPath || '' }))
}

export function volumeRowsToMounts(rows: VolumeRow[]): VolumeMount[] {
  return rows
    .filter((r) => r.name.trim() && r.mountPath.trim())
    .map((r) =>
      create(VolumeMountSchema, {
        name: r.name.trim(),
        mountPath: r.mountPath.trim(),
      }),
    )
}

export function volumeRowsToJson(rows: VolumeRow[]): string {
  return JSON.stringify(
    volumeRowsToMounts(rows).map((m) => ({ name: m.name, mount_path: m.mountPath })),
  )
}

export function volumeJsonToRows(raw: string): VolumeRow[] {
  try {
    return volumeMountsToRows(parseVolumeMountsJson(raw || '[]'))
  } catch {
    return []
  }
}

type Props = {
  idPrefix: string
  rows: VolumeRow[]
  onChange: (rows: VolumeRow[]) => void
  disabled?: boolean
}

/** Interactive volume mount rows (#224) instead of free-text JSON. */
export function VolumeMountsEditor({ idPrefix, rows, onChange, disabled }: Props) {
  function update(index: number, patch: Partial<VolumeRow>) {
    onChange(rows.map((row, i) => (i === index ? { ...row, ...patch } : row)))
  }

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between gap-2">
        <Label>Volumes</Label>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={disabled}
          onClick={() => onChange([...rows, { name: '', mountPath: '' }])}
        >
          <Plus data-icon="inline-start" /> Add volume
        </Button>
      </div>
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          No volumes. Named Docker volumes stay on the assigned node.
        </p>
      ) : (
        <ul className="space-y-2">
          {rows.map((row, index) => (
            <li key={`${idPrefix}-${index}`} className="flex items-center gap-2">
              <Input
                className="font-mono"
                placeholder="name"
                value={row.name}
                disabled={disabled}
                aria-label={`Volume name ${index + 1}`}
                onChange={(e) => update(index, { name: e.target.value })}
              />
              <Input
                className="font-mono"
                placeholder="/mount/path"
                value={row.mountPath}
                disabled={disabled}
                aria-label={`Mount path ${index + 1}`}
                onChange={(e) => update(index, { mountPath: e.target.value })}
              />
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                disabled={disabled}
                aria-label={`Remove volume ${row.name || index + 1}`}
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
