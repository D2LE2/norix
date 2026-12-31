import { useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import type { Sandbox } from '../../../gen/v1/sandbox_pb'
import { useLocale } from '../../../shared/i18n'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { lines } from '../lib/sandbox'
import { setEgress } from '../services/sandboxes-api'
import { NetworkFields, type Network } from './NetworkFields'

/** What it reaches. The answer of the server comes when the node has already changed it. */
export function SandboxNetwork({ sandbox, onChanged }: { sandbox: Sandbox; onChanged: () => void }) {
  const { t, apiError } = useLocale()
  const [network, setNetwork] = useState<Network>({
    mode: sandbox.egressMode === 'open' ? 'all' : sandbox.egressAllow.length ? 'some' : 'none', addresses: sandbox.egressAllow.join('\n'),
  })
  const [state, setState] = useState<'' | 'applying' | 'applied'>('')
  const [wrong, setWrong] = useState('')
  const [error, setError] = useState('')

  async function save(event: FormEvent) {
    event.preventDefault()
    const allow = network.mode === 'some' ? lines(network.addresses) : []
    setWrong(network.mode === 'some' && !allow.length ? t('sandboxes.net.empty') : '')
    if (network.mode === 'some' && !allow.length) return
    setState('applying')
    setError('')
    try {
      await setEgress(sandbox.id, network.mode === 'all' ? 'open' : 'restricted', allow)
      setState('applied')
    } catch (cause) {
      setError(apiError(cause))
      setState('')
    }
    onChanged()
  }

  if (sandbox.agentPending) return <LayerCard title={t('sandboxes.internet')}><p className="max-w-[70ch] text-sm text-fg-dim">{t('sandboxes.net.installing')}</p></LayerCard>
  return (
    <LayerCard title={t('sandboxes.internet')} description={t('sandboxes.net.always')}>
      <form className="flex max-w-2xl flex-col gap-6" onSubmit={(event) => void save(event)}>
        <NetworkFields value={network} onChange={(value) => { setNetwork(value); setState('') }} disabled={state === 'applying'} error={wrong} />
        {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
        <div className="flex flex-wrap items-center gap-4">
          <Button type="submit" disabled={state === 'applying'}>{t('sandboxes.net.save')}</Button>
          {state ? <StatusBadge live tone={state === 'applied' ? 'ok' : 'busy'} label={t(`sandboxes.net.${state}`)} /> : null}
        </div>
      </form>
    </LayerCard>
  )
}
