import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { SandboxModel } from '../../../gen/v1/sandbox_pb'
import { useLocale } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { Options } from '../../outside/components/parts'
import { wholeNumber } from '../lib/models'
import { connectModel } from '../services/sandboxes-api'
import { Choice, FormEnd, useSend } from './SandboxCopies'

const EXAMPLE = 'https://models.example.com/v1'
export const NEW_MODEL = { provider: 'anthropic', address: '', key: '', daily: '2000000', free: false, name: '', perMinute: '' }
export type NewModel = typeof NEW_MODEL

/** If what is written can be sent: the limits are numbers. */
export const isGood = (model: NewModel) => (model.free || wholeNumber(model.daily) !== null) && (!model.perMinute.trim() || wholeNumber(model.perMinute) !== null)
export const connect = (model: NewModel) => connectModel({
  provider: model.provider, address: model.provider === 'compatible' ? model.address.trim() : '', key: model.key.trim(), name: model.name.trim(),
  noBudget: model.free, dailyTokens: BigInt(model.free ? 0 : wholeNumber(model.daily) ?? 0), requestsPerMinute: wholeNumber(model.perMinute) ?? 0,
})

/** The same in "Models" and in the form of a new agent. */
export function ModelFields({ value, onChange, disabled, only }: { value: NewModel; onChange: (value: NewModel) => void; disabled: boolean; only?: string[] }) {
  const { t } = useLocale()
  const set = (change: Partial<NewModel>) => onChange({ ...value, ...change })
  const compatible = value.provider === 'compatible'
  const providers = [{ value: 'anthropic', label: t('models.of.anthropic') }, { value: 'openai', label: t('models.of.openai') }, { value: 'compatible', label: t('models.compatible') }]
  return (
    <>
      <Options name="provider" title={t('models.provider')} value={value.provider} onChange={(provider) => set({ provider })} disabled={disabled} options={providers.filter((item) => !only || only.includes(item.value))} />
      {compatible ? (
        <FormField label={t('models.address')} help={t('models.addressHelp')}>
          {(field) => <Input {...field} required autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" placeholder={EXAMPLE} disabled={disabled} value={value.address} onChange={(event) => set({ address: event.target.value })} />}
        </FormField>
      ) : null}
      <FormField label={t('sandboxes.modelKey')} help={t(compatible ? 'models.keyHelpCompatible' : 'models.keyHelp')}>
        {(field) => <PasswordInput {...field} required={!compatible} autoComplete="off" disabled={disabled} value={value.key} onChange={(event) => set({ key: event.target.value })} />}
      </FormField>
      <FormField label={t('models.daily')} help={t('models.dailyHelp')} error={value.free || wholeNumber(value.daily) !== null ? undefined : t('models.numberWrong')}>
        {(field) => <Input {...field} inputMode="numeric" autoComplete="off" disabled={disabled || value.free} value={value.free ? '' : value.daily} onChange={(event) => set({ daily: event.target.value })} />}
      </FormField>
      <Choice label={t('models.free')} checked={value.free} onChange={(free) => set({ free })} disabled={disabled} />
      <details>
        <summary className="cursor-pointer text-sm font-[650]">{t('sandboxes.more')}</summary>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <FormField label={t('models.name')} help={t('models.nameHelp')}>
            {(field) => <Input {...field} autoComplete="off" maxLength={60} disabled={disabled} value={value.name} onChange={(event) => set({ name: event.target.value })} />}
          </FormField>
          <FormField label={t('models.perMinute')} help={t('models.perMinuteHelp')} error={!value.perMinute.trim() || wholeNumber(value.perMinute) !== null ? undefined : t('models.numberWrong')}>
            {(field) => <Input {...field} inputMode="numeric" autoComplete="off" disabled={disabled} value={value.perMinute} onChange={(event) => set({ perMinute: event.target.value })} />}
          </FormField>
        </div>
      </details>
    </>
  )
}

export function ConnectForm({ onClose, onDone }: { onClose: () => void; onDone: (model: SandboxModel) => void }) {
  const { t } = useLocale()
  const { busy, error, send } = useSend()
  const [model, setModel] = useState(NEW_MODEL)
  function submit(event: FormEvent) {
    event.preventDefault()
    void send(async () => {
      const made = await connect(model)
      if (!made) throw new Error('empty answer')
      // The page of the model says that its key was refused.
      if (made.state !== 'key_refused') toast.success(t('models.connected', { name: made.name }))
      onDone(made)
    })
  }
  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{t('models.connect')}</DialogTitle>
        <DialogDescription>{t('models.connectHint')}</DialogDescription>
      </DialogHeader>
      <ModelFields value={model} onChange={setModel} disabled={busy} />
      <FormEnd busy={busy} error={error} wait={t('models.busy')} action={t('models.connectGo')} onClose={onClose} disabled={!isGood(model)} />
    </form>
  )
}
