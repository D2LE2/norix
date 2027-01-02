import { useState, type FormEvent } from 'react'
import { Plug, Plus } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import type { Sandbox, SandboxPort } from '../../../gen/v1/sandbox_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormField } from '../../../shared/ui/Form'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { SecretText } from '../../../shared/ui/SecretText'
import { Options } from '../../outside/components/parts'
import { closePort, openPort } from '../services/sandboxes-api'

const ACCESS = ['token', 'private', 'public']
const GUIDE = 'https://github.com/D2LE2/norix/blob/main/docs/user/sandboxes.md#ports'
const EXAMPLES = { port: '8000', domain: 'demo.example.com' }

export function SandboxPorts({ sandbox, available, onChanged }: { sandbox: Sandbox; available: boolean; onChanged: () => void }) {
  const { t } = useLocale()
  const [adding, setAdding] = useState(false)
  const [made, setMade] = useState<SandboxPort | null>(null)
  const [closing, setClosing] = useState<SandboxPort | null>(null)
  const close = () => { setAdding(false); setMade(null) }

  if (!available) return <ResourceEmpty framed icon={<Plug />} title={t('sandboxes.ports.off')} description={t('sandboxes.ports.offHint')} actionLabel={t('sandboxes.offAction')} actionHref={GUIDE} />
  return (
    <>
      {sandbox.ports.length ? (
        <LayerCard flush title={t('sandboxes.ports')} actions={<Button type="button" variant="outline" onClick={() => setAdding(true)}><Plus data-icon="inline-start" aria-hidden />{t('sandboxes.ports.open')}</Button>}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('sandboxes.ports.port')}</th>
                <th scope="col">{t('outside.address')}</th>
                <th scope="col">{t('sandboxes.ports.who')}</th>
                <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {sandbox.ports.map((port) => (
                <tr key={port.port}>
                  <td className="nx-cell-primary">{port.port}</td>
                  <td data-label={t('outside.address')}><a href={port.url} target="_blank" rel="noreferrer" className="nx-mono inline-flex min-h-6 items-center text-xs text-brand-text hover:underline [overflow-wrap:anywhere]">{port.url}</a></td>
                  <td data-label={t('sandboxes.ports.who')}>{t(`sandboxes.ports.${port.access}` as MessageKey)}</td>
                  <td className="nx-cell-actions"><Button type="button" size="sm" variant="outline" aria-label={t('sandboxes.ports.closeNamed', { port: port.port })} onClick={() => setClosing(port)}>{t('sandboxes.ports.close')}</Button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </LayerCard>
      ) : (
        <ResourceEmpty framed icon={<Plug />} title={t('sandboxes.ports.none')} description={t('sandboxes.ports.noneHint')} actionLabel={t('sandboxes.ports.open')} onAction={() => setAdding(true)} />
      )}
      <Dialog open={adding || !!made} onOpenChange={(open) => { if (!open) close() }}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          {made ? (
            <div className="flex min-w-0 flex-col gap-6">
              <DialogHeader>
                <DialogTitle>{t('sandboxes.ports.tokenTitle', { port: made.port })}</DialogTitle>
                <DialogDescription>{t('sandboxes.ports.tokenHint')}</DialogDescription>
              </DialogHeader>
              <SecretText value={`${made.url}${made.url.endsWith('/') ? '' : '/'}?norix_token=${made.token}`} testId="port-token">
                <Button type="button" variant="outline" onClick={close}>{t('outside.key.done')}</Button>
              </SecretText>
            </div>
          ) : adding ? <PortForm id={sandbox.id} open={sandbox.ports.map((port) => port.port)} onClose={close} onDone={(port) => { setAdding(false); if (port.token) setMade(port); else toast.success(t('sandboxes.ports.opened', { port: port.port })); onChanged() }} /> : null}
        </DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={!!closing}
        onOpenChange={(open) => { if (!open) setClosing(null) }}
        title={t('sandboxes.ports.closeTitle', { port: closing?.port ?? '' })}
        description={t('sandboxes.ports.closeBody')}
        actionLabel={t('sandboxes.ports.close')}
        onConfirm={() => closePort(sandbox.id, closing?.port ?? 0)}
        success={t('sandboxes.ports.closed', { port: closing?.port ?? '' })}
        onDone={onChanged}
      />
    </>
  )
}

function PortForm({ id, open, onClose, onDone }: { id: string; open: number[]; onClose: () => void; onDone: (port: SandboxPort) => void }) {
  const { t, apiError } = useLocale()
  const [port, setPort] = useState('')
  const [access, setAccess] = useState('token')
  const [domain, setDomain] = useState('')
  const [wrong, setWrong] = useState('')
  const [wrongName, setWrongName] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    const number = Number(port)
    const good = Number.isInteger(number) && number >= 1 && number <= 65535
    // Opening it again would change its key, and who can enter.
    const taken = open.includes(number)
    setWrong(taken ? t('sandboxes.ports.taken') : good ? '' : t('sandboxes.ports.wrong'))
    if (!good || taken) return
    setBusy(true)
    setError('')
    setWrongName('')
    const name = domain.trim().toLowerCase()
    try {
      const opened = await openPort(id, number, access, name)
      if (!opened) throw new Error('empty answer')
      onDone(opened)
    } catch (cause) {
      // What the panel says about the name has the name in it.
      if (name && String(cause).includes(name)) setWrongName(apiError(cause))
      else setError(apiError(cause))
      setBusy(false)
    }
  }
  return (
    <form className="flex min-w-0 flex-col gap-6" noValidate onSubmit={(event) => void submit(event)}>
      <DialogHeader><DialogTitle>{t('sandboxes.ports.open')}</DialogTitle></DialogHeader>
      <FormField label={t('sandboxes.ports.port')} error={wrong}>
        {(field) => <Input {...field} inputMode="numeric" autoComplete="off" placeholder={EXAMPLES.port} disabled={busy} value={port} onChange={(event) => setPort(event.target.value)} />}
      </FormField>
      <Options name="access" title={t('sandboxes.ports.who')} value={access} onChange={setAccess} disabled={busy} options={ACCESS.map((value) => ({ value, label: t(`sandboxes.ports.${value}` as MessageKey) }))} />
      {access === 'public' ? <p className="text-sm text-warn-text">{t('sandboxes.ports.publicRisk')}</p> : null}
      <details>
        <summary className="cursor-pointer text-sm font-[650]">{t('sandboxes.ports.own')}</summary>
        <div className="mt-4">
          <FormField label={t('sandboxes.ports.name')} help={t('sandboxes.ports.ownHint')} error={wrongName}>
            {(field) => <Input {...field} autoComplete="off" autoCapitalize="none" spellCheck={false} placeholder={EXAMPLES.domain} disabled={busy} value={domain} onChange={(event) => setDomain(event.target.value)} />}
          </FormField>
        </div>
      </details>
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy}>{t('sandboxes.ports.open')}</Button>
      </DialogFooter>
    </form>
  )
}
