import { Textarea } from '@/components/ui/textarea'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { Options } from '../../outside/components/parts'

/** What a sandbox reaches. */
export type Network = { mode: 'none' | 'some' | 'all'; addresses: string }

export function NetworkFields({ value, onChange, disabled, error }: { value: Network; onChange: (value: Network) => void; disabled?: boolean; error?: string }) {
  const { t } = useLocale()
  return (
    <div className="flex flex-col gap-4">
      <Options name="network" title={t('sandboxes.internet')} value={value.mode} onChange={(mode) => onChange({ ...value, mode: mode as Network['mode'] })} disabled={disabled} options={[
        { value: 'none', label: t('sandboxes.net.none') }, { value: 'some', label: t('sandboxes.net.some') }, { value: 'all', label: t('sandboxes.net.all') },
      ]} />
      {value.mode === 'some' ? (
        <FormField label={t('sandboxes.net.addresses')} error={error}>
          {(field) => <Textarea {...field} rows={3} spellCheck={false} className="font-mono" placeholder={EXAMPLE} disabled={disabled} value={value.addresses} onChange={(event) => onChange({ ...value, addresses: event.target.value })} />}
        </FormField>
      ) : null}
      {value.mode === 'all' ? <p className="text-sm text-warn-text">{t('sandboxes.net.warning')}</p> : null}
    </div>
  )
}

const EXAMPLE = 'pypi.org:443'
