import { Field, FieldLabel } from '@/components/ui/field'
import { useLocale } from '../../../shared/i18n'
import { FormSelect } from '../../../shared/ui/FormSelect'

export type When = { push: boolean; pull: boolean }

/** What Norix does alone with the changes of a repository. */
export function WhenFields({ value, onChange, disabled }: { value: When; onChange: (value: When) => void; disabled?: boolean }) {
  const { t } = useLocale()
  return (
    <div className="grid gap-5 sm:grid-cols-2">
      <Field>
        <FieldLabel htmlFor="git-on-push">{t('repositories.onPush')}</FieldLabel>
        <FormSelect id="git-on-push" disabled={disabled} value={value.push ? 'deploy' : 'nothing'} onValueChange={(next) => onChange({ ...value, push: next === 'deploy' })} options={[{ value: 'deploy', label: t('repositories.onPush.deploy') }, { value: 'nothing', label: t('repositories.nothing') }]} />
      </Field>
      <Field>
        <FieldLabel htmlFor="git-on-pull">{t('repositories.onPull')}</FieldLabel>
        <FormSelect id="git-on-pull" disabled={disabled} value={value.pull ? 'preview' : 'nothing'} onValueChange={(next) => onChange({ ...value, pull: next === 'preview' })} options={[{ value: 'nothing', label: t('repositories.nothing') }, { value: 'preview', label: t('repositories.onPull.preview') }]} />
        {value.pull ? <p className="text-sm text-fg-dim">{t('repositories.onPull.hint')}</p> : null}
      </Field>
    </div>
  )
}
