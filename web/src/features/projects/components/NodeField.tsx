import { useEffect, useState } from 'react'
import { Field, FieldLabel } from '@/components/ui/field'
import type { Node } from '../../../gen/v1/agent_pb'
import { listNodes } from '../../nodes/services/nodes-api'
import { useLocale } from '../../../shared/i18n'
import { nodeCanRunContainers } from '../../../shared/lib/format'
import { FormSelect } from '../../../shared/ui/FormSelect'

const AUTOMATIC = 'auto'

/** Server where the replicas go while it can take them (#574). An empty value is automatic. */
export function NodeField({ id, value, onChange, disabled }: {
  id: string
  value: string
  onChange: (value: string) => void
  disabled?: boolean
}) {
  const { t } = useLocale()
  const [nodes, setNodes] = useState<Node[]>([])
  useEffect(() => {
    let cancelled = false
    void listNodes().then((items) => { if (!cancelled) setNodes(items) }).catch(() => { /* automatic still works */ })
    return () => { cancelled = true }
  }, [])
  // The saved server stays in the list when it is offline: hiding it would look like automatic.
  const options = nodes
    .filter((node) => nodeCanRunContainers(node) || node.id === value)
    .map((node) => ({
      value: node.id,
      label: nodeCanRunContainers(node)
        ? t('appDetail.field.nodeFree', { name: node.name, memory: String(node.memoryFreeMb) })
        : `${node.name} (${node.status})`,
    }))
  if (value && !options.some((option) => option.value === value)) options.push({ value, label: value })
  return (
    <Field>
      <FieldLabel htmlFor={id}>{t('appDetail.field.node')}</FieldLabel>
      <FormSelect
        id={id}
        value={value || AUTOMATIC}
        onValueChange={(next) => onChange(next === AUTOMATIC ? '' : next)}
        disabled={disabled}
        options={[{ value: AUTOMATIC, label: t('appDetail.field.nodeAuto') }, ...options]}
      />
      <p className="text-xs text-muted-foreground">{t(value ? 'appDetail.field.nodeChosenHint' : 'appDetail.field.nodeAutoHint')}</p>
    </Field>
  )
}
