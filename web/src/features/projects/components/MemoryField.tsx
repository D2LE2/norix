import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useLocale } from '../../../shared/i18n'

export const DEFAULT_MEMORY_MB = 512
/** The agent never gives an application less than this. */
export const MIN_MEMORY_MB = 64

/** Memory limit of each replica, in MB (#573). Without `value` the form reads it by its name. */
export function MemoryField({ id, value, onChange, disabled }: {
  id: string
  value?: number
  onChange?: (value: number) => void
  disabled?: boolean
}) {
  const { t } = useLocale()
  const controlled = onChange
    ? { value: value || '', onChange: (e: { target: { value: string } }) => onChange(Number(e.target.value)) }
    : { defaultValue: DEFAULT_MEMORY_MB }
  return (
    <Field>
      <FieldLabel htmlFor={id}>{t('appDetail.field.memory')}</FieldLabel>
      <Input id={id} name="memory" type="number" min={MIN_MEMORY_MB} step={1} required disabled={disabled} {...controlled} />
      <p className="text-xs text-muted-foreground">{t(onChange ? 'appDetail.field.memoryEditHint' : 'appDetail.field.memoryHint')}</p>
    </Field>
  )
}
