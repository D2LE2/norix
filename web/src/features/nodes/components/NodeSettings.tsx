import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import type { Node } from '../../../gen/v1/agent_pb'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { MoreOptions } from '../../resources/ConfigureResourcePage'
import { deleteNode, revokeNodeToken, rotateNodeToken, setNodeClientCert, updateNodeSchedule, type NodeResource } from '../services/nodes-api'

type Asking = '' | 'key' | 'permission' | 'remove'

export function NodeSettings({ node, resources, canChange, onChanged }: { node: Node; resources: NodeResource[]; canChange: boolean; onChanged: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState<Asking>('')
  const off = busy || !canChange
  const close = (open: boolean) => { if (!open) setAsking('') }

  async function run(action: () => Promise<unknown>, done: string) {
    setBusy(true)
    try {
      await action()
      toast.success(done)
      await onChanged()
    } catch (cause) {
      toast.error(apiError(cause))
    } finally {
      setBusy(false)
    }
  }
  function onSchedule(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const zone = String(new FormData(event.currentTarget).get('zone') ?? '').trim() || 'default'
    void run(() => updateNodeSchedule({ nodeId: node.id, role: node.role || 'worker', zone, labels: node.labels ?? {} }), t('appDetail.saved'))
  }
  function onCertificate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const value = String(new FormData(event.currentTarget).get('certificate') ?? '').trim()
    void run(() => setNodeClientCert(node.id, value), t(value ? 'nodes.cert.saved' : 'nodes.cert.cleared'))
  }

  const facts = [
    [t('nodes.hostname'), node.capabilities?.hostname || '—'],
    [t('nodes.size'), t('nodes.sizeValue', { cores: String(node.capabilities?.cpuCores ?? 0), memory: String(node.capabilities?.memoryTotalMb ?? 0) })],
    [t('nodes.agentVersion'), node.capabilities?.agentVersion || '—'],
    ['Docker', t(node.capabilities?.dockerSocket ? 'ui.yes' : 'ui.no')],
    ['KVM', t(node.capabilities?.kvmLevel ? 'ui.yes' : 'ui.no')],
    ['ID', node.id],
  ]

  return (
    <>
      <LayerCard title={t('nodes.placement')}>
        <form className="flex max-w-xl flex-col gap-5" onSubmit={onSchedule}>
          <Field>
            <FieldLabel htmlFor="node-zone">{t('ui.zone')}</FieldLabel>
            <Input id="node-zone" name="zone" autoComplete="off" disabled={off} defaultValue={node.zone || 'default'} />
            <p className="text-sm text-fg-faint">{t('nodes.zoneHint')}</p>
          </Field>
          <Button type="submit" className="self-start" disabled={off}>{t('ui.saveChanges')}</Button>
        </form>
        {node.isLocal ? null : (
          <MoreOptions>
            <form className="flex max-w-xl flex-col gap-4" onSubmit={onCertificate}>
              <Field>
                <FieldLabel htmlFor="node-certificate">{t('nodes.cert.label')}</FieldLabel>
                <Input id="node-certificate" name="certificate" autoComplete="off" spellCheck={false} disabled={off} />
                <p className="text-sm text-fg-faint">{t(node.clientCertConfigured ? 'nodes.cert.has' : 'nodes.cert.hint')}</p>
              </Field>
              <Button type="submit" variant="outline" className="self-start" disabled={off}>{t('nodes.cert.save')}</Button>
            </form>
            <div className="flex flex-wrap items-center gap-3">
              <Button type="button" variant="outline" disabled={off || node.credentialRotatePending} onClick={() => setAsking('key')}>{t('nodes.rotate')}</Button>
              {node.credentialRotatePending ? <span role="status" className="text-sm text-fg-dim">{t('nodes.rotate.done')}</span> : null}
              {node.tokenRevoked ? null : <Button type="button" variant="destructive" disabled={off} onClick={() => setAsking('permission')}>{t('destroy.revokeNodeAction')}</Button>}
            </div>
          </MoreOptions>
        )}
      </LayerCard>
      <LayerCard title={t('nodes.facts')}>
        <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-2">
          {facts.map(([name, value]) => (
            <div key={name}>
              <dt className="text-fg-dim">{name}</dt>
              <dd className="[overflow-wrap:anywhere]">{value}</dd>
            </div>
          ))}
        </dl>
      </LayerCard>
      {node.isLocal ? null : (
        <LayerCard title={t('nodes.remove')} description={resources.length ? t('nodes.removeBlocked', { names: resources.map((item) => item.name).join(', ') }) : t('nodes.removeHint')}>
          <Button type="button" variant="destructive" disabled={off || resources.length > 0} onClick={() => setAsking('remove')}>{t('nodes.remove')}</Button>
        </LayerCard>
      )}
      <ConfirmDestructiveDialog
        open={asking === 'key'}
        onOpenChange={close}
        title={t('nodes.rotate')}
        description={t('nodes.rotate.body', { name: node.name })}
        actionLabel={t('nodes.rotate')}
        onConfirm={() => rotateNodeToken(node.id)}
        success={t('nodes.rotate.done')}
        onDone={onChanged}
      />
      <ConfirmDestructiveDialog
        open={asking === 'permission'}
        onOpenChange={close}
        title={t('destroy.revokeNodeTitle')}
        description={t('destroy.revokeNodeBody', { name: node.name })}
        confirmText={node.name}
        actionLabel={t('destroy.revokeNodeAction')}
        onConfirm={() => revokeNodeToken(node.id)}
        success={t('nodes.revokeNotice')}
        onDone={onChanged}
      />
      <ConfirmDestructiveDialog
        open={asking === 'remove'}
        onOpenChange={close}
        title={t('nodes.removeTitle')}
        description={t('nodes.removeHint')}
        actionLabel={t('nodes.remove')}
        onConfirm={() => deleteNode(node.id)}
        success={t('nodes.removed')}
        onDone={() => navigate('/nodes', { replace: true })}
      />
    </>
  )
}
