import { useEffect, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import type { SandboxAgent } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { ProjectField } from '../../../shared/ui/ProjectField'
import { MaturityTag } from '../../../shared/ui/StatusBadge'
import { Options } from '../../outside/components/parts'
import { DURATIONS, lines, parseSecrets, TEMPLATES } from '../lib/sandbox'
import { createSandbox, getPlace, listAgents } from '../services/sandboxes-api'
import { NetworkFields, type Network } from './NetworkFields'

const EXAMPLES = { name: 'lab', also: 'github.com:443', secret: 'API_KEY=…' }
const MEMORY = ['256', '512', '1024', '2048']
const IDLE = ['0', '900', '3600']
/** Without a choice, the server uses this one, or the one of the agent. */
const DEFAULT_MEMORY = '512'

/** For code, or for a coding agent (#647): each one shows only its fields. */
export function SandboxForm({ projects, onClose }: { projects: Project[]; onClose: () => void }) {
  const { t, locale, apiError } = useLocale()
  const navigate = useNavigate()
  const [purpose, setPurpose] = useState('code')
  const [name, setName] = useState('')
  const [projectId, setProjectId] = useState(projects[0].id)
  const [template, setTemplate] = useState('python')
  const [network, setNetwork] = useState<Network>({ mode: 'none', addresses: '' })
  const [duration, setDuration] = useState('')
  const [memory, setMemory] = useState('')
  const [cpu, setCpu] = useState('1')
  const [idle, setIdle] = useState('0')
  const [secrets, setSecrets] = useState('')
  const [agents, setAgents] = useState<SandboxAgent[]>([])
  const [agentId, setAgentId] = useState('')
  const [providerName, setProvider] = useState('')
  const [key, setKey] = useState('')
  const [also, setAlso] = useState(EXAMPLES.also)
  const [place, setPlace] = useState<{ node: string; tier: string } | { problem: string } | null>(null)
  const [wrong, setWrong] = useState<{ network?: string; secrets?: string }>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const forAgent = purpose === 'agent'
  const agent = agents.find((item) => item.id === agentId) ?? agents[0]
  const provider = agent?.providers.find((item) => item.name === providerName) ?? agent?.providers.find((item) => item.name === 'Anthropic') ?? agent?.providers[0]
  const reaches = network.mode !== 'none'
  const time = duration || (forAgent ? '86400' : '3600')

  useEffect(() => {
    listAgents().then(setAgents, (cause) => setError(apiError(cause)))
  }, [apiError])
  const chosen = forAgent ? agent?.id : ''
  useEffect(() => {
    let old = false
    if (chosen === undefined) return
    getPlace({ memoryMb: Number(memory), network: reaches, agent: chosen }).then(
      ({ nodeName, tier }) => { if (!old) setPlace({ node: nodeName, tier }) },
      (cause) => { if (!old) setPlace({ problem: apiError(cause) }) },
    )
    return () => { old = true }
  }, [chosen, memory, reaches, apiError])

  async function submit(event: FormEvent) {
    event.preventDefault()
    const kept = parseSecrets(secrets)
    const found = {
      network: !forAgent && network.mode === 'some' && !lines(network.addresses).length ? t('sandboxes.net.empty') : undefined,
      secrets: kept ? undefined : t('sandboxes.secretsWrong'),
    }
    setWrong(found)
    if (found.network || !kept) return
    setBusy(true)
    setError('')
    try {
      const made = await createSandbox({
        projectId, name: name.trim(), ttlSeconds: Number(time), memoryMb: Number(memory), cpu: Number(cpu), idleTimeoutSeconds: Number(idle),
        ...(forAgent && agent && provider
          ? { agent: agent.id, egressAllow: lines(also), secrets: { ...kept, [provider.secret]: key.trim() } }
          : { template, egressMode: network.mode === 'all' ? 'open' : 'restricted', egressAllow: network.mode === 'some' ? lines(network.addresses) : [], secrets: kept }),
      })
      navigate(`/sandboxes/${made.id}`)
    } catch (cause) {
      setError(apiError(cause))
      setBusy(false)
    }
  }

  const strong = !!place && 'tier' in place && place.tier !== 'container'
  const where = !place ? '' : 'problem' in place ? place.problem : strong ? t(place.tier === 'microvm' ? 'sandboxes.where.microvm' : 'sandboxes.where.gvisor', { node: place.node }) : place.node ? t('sandboxes.where.container', { node: place.node }) : t('sandboxes.where.panel')
  const refused = !!place && 'problem' in place

  return (
    <form className="flex min-w-0 flex-col gap-6" onSubmit={(event) => void submit(event)}>
      <DialogHeader>
        <DialogTitle>{t('sandboxes.create')}</DialogTitle>
      </DialogHeader>
      <Options name="purpose" title={t('sandboxes.what')} value={purpose} onChange={setPurpose} disabled={busy} options={[{ value: 'code', label: t('sandboxes.forCode') }, { value: 'agent', label: t('sandboxes.forAgent') }]} />
      <FormField label={t('ui.name')}>
        {(field) => <Input {...field} required autoComplete="off" maxLength={60} placeholder={EXAMPLES.name} disabled={busy} value={name} onChange={(event) => setName(event.target.value)} />}
      </FormField>
      <ProjectField projects={projects} value={projectId} onChange={setProjectId} disabled={busy} />
      {!forAgent ? (
        <>
          <Options name="template" title={t('sandboxes.starts')} value={template} onChange={setTemplate} disabled={busy} options={TEMPLATES.map((item) => ({ value: item.value, label: t(item.label) }))} />
          <NetworkFields value={network} onChange={setNetwork} disabled={busy} error={wrong.network} />
        </>
      ) : agent && provider ? (
        <>
          <fieldset className="flex min-w-0 flex-col gap-2" disabled={busy}>
            <legend className="mb-2 flex items-center gap-2 text-sm font-medium text-fg-dim">{t('sandboxes.agent')}<MaturityTag level="experimental" /></legend>
            {agents.map((item) => (
              <label key={item.id} className="flex cursor-pointer items-start gap-3 rounded-lg border border-[var(--nx-control-border)] p-3 text-sm has-checked:border-brand-text has-checked:bg-[var(--nx-brand-wash)] has-focus-visible:outline-2 has-focus-visible:outline-brand-text">
                <input type="radio" name="agent" className="mt-1 size-4 shrink-0 accent-[var(--nx-brand)]" checked={agent.id === item.id} onChange={() => setAgentId(item.id)} />
                <span className="min-w-0">
                  <strong className="font-[650]">{item.name}</strong> <span className="text-fg-dim">{item.version} · {item.license}</span>
                  <span className="block text-fg-dim">{item.about[locale] ?? item.about.en}</span>
                </span>
              </label>
            ))}
          </fieldset>
          <Options name="model" title={t('sandboxes.model')} value={provider.name} onChange={setProvider} disabled={busy} options={agent.providers.map((item) => ({ value: item.name, label: item.name }))} />
          <FormField label={t('sandboxes.modelKey')} help={t('sandboxes.modelKeyHelp')}>
            {(field) => <PasswordInput {...field} required autoComplete="off" disabled={busy} value={key} onChange={(event) => setKey(event.target.value)} />}
          </FormField>
          <FormField label={t('sandboxes.also')} help={t('sandboxes.alsoHelp')}>
            {(field) => <Textarea {...field} rows={2} spellCheck={false} className="font-mono" disabled={busy} value={also} onChange={(event) => setAlso(event.target.value)} />}
          </FormField>
          <p className="text-sm text-warn-text">{t(strong ? 'sandboxes.agentRisk' : 'sandboxes.agentRiskWeak')}</p>
        </>
      ) : null}
      <FormField label={t('sandboxes.ends')}>
        {(field) => <FormSelect id={field.id} value={time} onValueChange={setDuration} disabled={busy} className="w-full" options={DURATIONS.map((value) => ({ value, label: t(`sandboxes.t${value}` as MessageKey) }))} />}
      </FormField>
      <details className="group">
        <summary className="cursor-pointer text-sm font-[650]">{t('sandboxes.more')}</summary>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <FormField label={t('sandboxes.memory')}>
            {(field) => <FormSelect id={field.id} value={memory || (forAgent ? 'agent' : DEFAULT_MEMORY)} onValueChange={(value) => setMemory(value === 'agent' ? '' : value)} disabled={busy} className="w-full" options={[...(forAgent ? [{ value: 'agent', label: t('sandboxes.memoryDefault') }] : []), ...MEMORY.map((value) => ({ value, label: `${value} MB` }))]} />}
          </FormField>
          <FormField label={t('sandboxes.cpus')}>
            {(field) => <FormSelect id={field.id} value={cpu} onValueChange={setCpu} disabled={busy} className="w-full" options={['1', '2', '4'].map((value) => ({ value, label: value }))} />}
          </FormField>
          <FormField label={t('sandboxes.idle')} span>
            {(field) => <FormSelect id={field.id} value={idle} onValueChange={setIdle} disabled={busy} className="w-full" options={IDLE.map((value) => ({ value, label: t(`sandboxes.idle.${value}` as MessageKey) }))} />}
          </FormField>
          <FormField label={t('sandboxes.secrets')} help={t('sandboxes.secretsHelp')} error={wrong.secrets} span>
            {(field) => <Textarea {...field} rows={2} autoComplete="off" spellCheck={false} className="font-mono" placeholder={EXAMPLES.secret} disabled={busy} value={secrets} onChange={(event) => setSecrets(event.target.value)} />}
          </FormField>
        </div>
      </details>
      <p role="status" className={`min-h-6 text-sm ${refused ? 'text-err' : strong ? 'text-fg-dim' : 'text-warn-text'}`}>{busy ? t('sandboxes.creating') : where}</p>
      {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy || !name.trim() || refused || (forAgent && !agent)}>{t(forAgent ? 'sandboxes.goOpen' : 'sandboxes.go2')}</Button>
      </DialogFooter>
    </form>
  )
}
