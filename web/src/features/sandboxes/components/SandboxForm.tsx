import { useEffect, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import type { SandboxAgent, SandboxModel, SandboxPolicy, SandboxSnapshot, SandboxVolume } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { FormField } from '../../../shared/ui/Form'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { PasswordInput } from '../../../shared/ui/PasswordInput'
import { ProjectField } from '../../../shared/ui/ProjectField'
import { MaturityTag } from '../../../shared/ui/StatusBadge'
import { Options } from '../../outside/components/parts'
import { leastIsolation, ruleProblem, type RuleProblem } from '../lib/rules'
import { modelState } from '../lib/models'
import { DURATIONS, lines, parseSecrets, TEMPLATES } from '../lib/sandbox'
import { groupTemplates, type Template } from '../lib/saved'
import { createSandbox, getPlace, listAgents, listModels, listPolicies, listSnapshots, listTemplates, listVolumes } from '../services/sandboxes-api'
import { connect, isGood, ModelFields, NEW_MODEL } from './ModelFields'
import { NetworkFields, type Network } from './NetworkFields'
import { Choice } from './SandboxCopies'
import type { StartFrom } from './SavedPage'

const GUIDE = 'https://github.com/D2LE2/norix/blob/main/docs/user/sandboxes.md#micro-vms'
const EXAMPLES = { name: 'lab', also: 'github.com:443', secret: 'API_KEY=…' }
const MEMORY = ['256', '512', '1024', '2048']
const IDLE = ['900', '3600']
const ISOLATIONS = ['', 'require-microvm', 'require-gvisor'] as const
/** Without a choice, the server uses this one, or the one of the agent. */
const DEFAULT_MEMORY = '512'

/** The form is longer than its window, and the answer is at its end. */
const show = (item: HTMLElement | null) => item?.scrollIntoView({ block: 'nearest' })

type Place = { node: string; tier: string } | { problem: string; noMicrovm: boolean }
type Saved = { templates: Template[]; copies: SandboxSnapshot[]; volumes: SandboxVolume[]; policies: SandboxPolicy[] }
const NOTHING: Saved = { templates: [], copies: [], volumes: [], policies: [] }

/** Where it would start now. `undefined`: do not ask. */
function usePlace(asked: { memoryMb: number; network: boolean; agent: string; isolation: string } | undefined) {
  const { apiError } = useLocale()
  const [place, setPlace] = useState<Place | null>(null)
  const key = asked ? JSON.stringify(asked) : ''
  useEffect(() => {
    let old = false
    if (!key) return
    getPlace(JSON.parse(key)).then(
      ({ nodeName, tier }) => { if (!old) setPlace({ node: nodeName, tier }) },
      (cause) => { if (!old) setPlace({ problem: apiError(cause), noMicrovm: /no node can run a micro-VM/.test(String(cause)) }) },
    )
    return () => { old = true }
  }, [key, apiError])
  return place
}

/** The providers of models that an agent can use: each one is the variable that it reads. */
const PROVIDERS: Record<string, string[]> = { ANTHROPIC_API_KEY: ['anthropic'], OPENAI_API_KEY: ['openai', 'compatible'] }

/** For code, or for a coding agent (#647): each one shows only its fields. */
export function SandboxForm({ projects, from, onClose }: { projects: Project[]; from?: StartFrom; onClose: () => void }) {
  const { t, locale, apiError } = useLocale()
  const navigate = useNavigate()
  const [purpose, setPurpose] = useState('code')
  const [name, setName] = useState('')
  const [projectId, setProjectId] = useState(from?.projectId ?? projects[0].id)
  const [template, setTemplate] = useState(from ? 'saved' : 'python')
  const [savedValue, setSavedValue] = useState(from?.value ?? '')
  const [network, setNetwork] = useState<Network>({ mode: 'none', addresses: '' })
  const [duration, setDuration] = useState('')
  const [memory, setMemory] = useState('')
  const [cpu, setCpu] = useState('')
  const [idle, setIdle] = useState('0')
  const [secrets, setSecrets] = useState('')
  const [agents, setAgents] = useState<SandboxAgent[]>([])
  const [agentId, setAgentId] = useState('')
  const [providerName, setProvider] = useState('')
  const [key, setKey] = useState('')
  const [models, setModels] = useState<SandboxModel[] | null>(null)
  const [modelId, setModelId] = useState('')
  const [newModel, setNewModel] = useState(NEW_MODEL)
  const [also, setAlso] = useState(EXAMPLES.also)
  const [stays, setStays] = useState<Saved | null>(null)
  const [isolation, setIsolation] = useState('')
  const [volumeId, setVolumeId] = useState('')
  const [folder, setFolder] = useState('/data')
  const [rule, setRule] = useState<RuleProblem | null>(null)
  const [wrong, setWrong] = useState<{ network?: string; secrets?: string }>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const forAgent = purpose === 'agent'
  const agent = agents.find((item) => item.id === agentId) ?? agents[0]
  const provider = agent?.providers.find((item) => item.name === providerName) ?? agent?.providers.find((item) => item.name === 'Anthropic') ?? agent?.providers[0]
  // An agent of somebody else can read its key from another variable: then it stays inside, as before.
  const can = agent?.providers.flatMap((item) => PROVIDERS[item.secret] ?? []) ?? []
  const fits = models?.filter((item) => can.includes(item.provider)) ?? []
  const model = fits.find((item) => item.id === modelId) ?? (modelId === 'new' ? undefined : fits[0])
  const other = { ...newModel, provider: can.includes(newModel.provider) ? newModel.provider : can[0] }
  const reaches = network.mode !== 'none'
  const time = duration || (forAgent ? '86400' : '3600')

  useEffect(() => {
    listAgents().then(setAgents, (cause) => setError(apiError(cause)))
    listModels().then(setModels, (cause) => setError(apiError(cause)))
  }, [apiError])
  useEffect(() => {
    // Without them, the form still makes a sandbox.
    Promise.all([listTemplates(), listSnapshots(), listVolumes(), listPolicies()]).then(
      ([templates, copies, volumes, policies]) => setStays({ templates: groupTemplates(templates), copies: copies.filter((item) => item.state === 'ready'), volumes, policies }),
      () => setStays(NOTHING),
    )
  }, [])

  const loading = !!from && !stays
  // What is saved of this project, and the one that was chosen.
  const { templates: allTemplates, copies: allCopies, volumes: allVolumes, policies } = stays ?? NOTHING
  const templates = allTemplates.filter((item) => item.usable && item.newest.projectId === projectId)
  const copies = allCopies.filter((item) => item.projectId === projectId)
  const savedOptions = [
    ...templates.map((item) => ({ value: `t:${item.newest.name}`, label: t('sandboxes.whichTemplate', { name: item.newest.name }) })),
    ...copies.map((item) => ({ value: `c:${item.id}`, label: t('sandboxes.whichCopy', { name: item.name }) })),
  ]
  const hasSaved = savedOptions.length > 0
  // The other project may have nothing saved.
  const starts = template === 'saved' && !hasSaved && !loading ? 'python' : template
  const startsSaved = !forAgent && starts === 'saved'
  const which = savedOptions.some((item) => item.value === savedValue) ? savedValue : savedOptions[0]?.value ?? ''
  const fromTemplate = startsSaved ? templates.find((item) => `t:${item.newest.name}` === which)?.usable : undefined
  const fromCopy = startsSaved ? copies.find((item) => `c:${item.id}` === which) : undefined
  const saved = fromTemplate ?? fromCopy
  const savedNodes = fromCopy?.nodeNames.length ? fromCopy.nodeNames : saved ? [saved.nodeName] : []
  // With its programs inside, its size is the one that it had.
  const fixedSize = !!fromCopy?.memory || fromTemplate?.tier === 'microvm'

  const least = leastIsolation(policies, projectId)
  const wanted = least && (isolation === '' || least === 'require-microvm') ? least : isolation
  const chosen = forAgent ? agent?.id : ''
  const ask = (level: string) => (chosen === undefined ? undefined : { memoryMb: Number(memory), network: reaches, agent: chosen, isolation: level })
  const best = usePlace(ask(''))
  const strict = usePlace(wanted ? ask(wanted) : undefined)
  const free: Place | null = wanted ? strict : best
  const tier = saved?.tier || (free && 'tier' in free ? free.tier : '')
  const volumes = allVolumes.filter((item) => item.projectId === projectId && item.state === 'ready' && !item.usedBy && (item.tier === 'microvm') === (tier === 'microvm') && (!saved || savedNodes.includes(item.nodeName)))
  const volume = volumes.find((item) => item.id === volumeId)
  // What is saved and a volume are already in a node.
  const place: Place | null = saved && tier ? { node: volume?.nodeName ?? savedNodes[0] ?? '', tier } : volume && tier ? { node: volume.nodeName, tier } : startsSaved ? null : free
  const pauses = tier === 'microvm'

  async function submit(event?: FormEvent) {
    event?.preventDefault()
    // The button for it sends the request to the owners.
    const doNotAsk = !!event
    const kept = parseSecrets(secrets)
    const found = {
      network: !forAgent && network.mode === 'some' && !lines(network.addresses).length ? t('sandboxes.net.empty') : undefined,
      secrets: kept ? undefined : t('sandboxes.secretsWrong'),
    }
    setWrong(found)
    if (found.network || !kept) return
    setBusy(true)
    setError('')
    setRule(null)
    try {
      let using = model?.id ?? ''
      if (forAgent && can.length && !using) {
        // It stays in "Models", also when the sandbox cannot be made.
        const added = await connect(other)
        if (!added) throw new Error('empty answer')
        setModels([...(models ?? []), added])
        setModelId(added.id)
        using = added.id
        if (added.state === 'key_refused') throw new Error('the provider refused the key')
      }
      const made = await createSandbox({
        projectId, name: name.trim(), ttlSeconds: Number(time), memoryMb: fixedSize ? 0 : Number(memory), cpu: fixedSize ? 0 : Number(cpu) || (saved ? 0 : 1), idleTimeoutSeconds: Number(idle), doNotAsk,
        idleAction: idle !== '0' && pauses ? 'pause' : '', volumes: volume ? [{ volume: volume.id, path: folder.trim() }] : [],
        // Only a micro-VM can pause, so it has to be one.
        isolation: saved ? '' : wanted || (idle !== '0' && pauses ? 'require-microvm' : ''),
        ...(forAgent && agent && provider
          ? { agent: agent.id, egressAllow: lines(also), ...(can.length ? { modelId: using, secrets: kept } : { secrets: { ...kept, [provider.secret]: key.trim() } }) }
          : { ...(fromCopy ? { snapshotId: fromCopy.id } : { template: fromTemplate?.name ?? starts }), egressMode: network.mode === 'all' ? 'open' : 'restricted', egressAllow: network.mode === 'some' ? lines(network.addresses) : [], secrets: kept }),
      })
      navigate(`/sandboxes/${made.id}`)
    } catch (cause) {
      const problem = ruleProblem(t, cause)
      setRule(problem)
      setError(problem ? '' : apiError(cause))
      setBusy(false)
    }
  }

  const strong = !!place && 'tier' in place && place.tier !== 'container'
  const where = !place ? '' : 'problem' in place ? place.problem : strong ? t(place.tier === 'microvm' ? 'sandboxes.where.microvm' : 'sandboxes.where.gvisor', { node: place.node }) : saved ? t('sandboxes.where.saved', { node: place.node }) : place.node ? t('sandboxes.where.container', { node: place.node }) : t('sandboxes.where.panel')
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
          <Options name="template" title={t('sandboxes.starts')} value={starts} onChange={setTemplate} disabled={busy} options={[...TEMPLATES.map((item) => ({ value: item.value as string, label: t(item.label) })), ...(hasSaved || loading ? [{ value: 'saved', label: t('sandboxes.saved') }] : [])]} />
          {startsSaved && hasSaved ? (
            <FormField label={t('sandboxes.which')}>
              {(field) => <FormSelect id={field.id} className="w-full" value={which} onValueChange={setSavedValue} disabled={busy} options={savedOptions} />}
            </FormField>
          ) : null}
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
          {!can.length ? (
            <>
              <Options name="model" title={t('sandboxes.model')} value={provider.name} onChange={setProvider} disabled={busy} options={agent.providers.map((item) => ({ value: item.name, label: item.name }))} />
              <FormField label={t('sandboxes.modelKey')} help={t('sandboxes.modelKeyHelp')}>
                {(field) => <PasswordInput {...field} required autoComplete="off" disabled={busy} value={key} onChange={(event) => setKey(event.target.value)} />}
              </FormField>
            </>
          ) : !models ? null : (
            <>
              {fits.length ? (
                <FormField label={t('models.model')} help={model && model.state !== 'works' ? t(modelState(model).label) : undefined}>
                  {(field) => <FormSelect id={field.id} className="w-full" value={model?.id ?? 'new'} onValueChange={setModelId} disabled={busy} options={[...fits.map((item) => ({ value: item.id, label: item.name })), { value: 'new', label: t('models.another') }]} />}
                </FormField>
              ) : null}
              {model ? null : (
                <fieldset className="flex min-w-0 flex-col gap-6 rounded-2xl border border-[var(--nx-control-border)] p-4">
                  <legend className="px-2 text-sm font-medium text-fg-dim">{t('models.connect')}</legend>
                  <ModelFields value={other} onChange={setNewModel} disabled={busy} only={can} />
                </fieldset>
              )}
            </>
          )}
          <FormField label={t('sandboxes.also')} help={t('sandboxes.alsoHelp')}>
            {(field) => <Textarea {...field} rows={2} spellCheck={false} className="font-mono" disabled={busy} value={also} onChange={(event) => setAlso(event.target.value)} />}
          </FormField>
          <p className="text-sm text-warn-text">{t(can.length ? (strong ? 'models.agentRisk' : 'models.agentRiskWeak') : strong ? 'sandboxes.agentRisk' : 'sandboxes.agentRiskWeak')}</p>
        </>
      ) : null}
      <FormField label={t('sandboxes.ends')}>
        {(field) => <FormSelect id={field.id} value={time} onValueChange={setDuration} disabled={busy} className="w-full" options={DURATIONS.map((value) => ({ value, label: t(`sandboxes.t${value}` as MessageKey) }))} />}
      </FormField>
      <details className="group">
        <summary className="cursor-pointer text-sm font-[650]">{t('sandboxes.more')}</summary>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <FormField label={t('sandboxes.memory')}>
            {(field) => <FormSelect id={field.id} value={(!fixedSize && memory) || (forAgent || saved ? 'same' : DEFAULT_MEMORY)} onValueChange={(value) => setMemory(value === 'same' ? '' : value)} disabled={busy || fixedSize} className="w-full" options={[...(forAgent || saved ? [{ value: 'same', label: t(forAgent ? 'sandboxes.memoryDefault' : 'sandboxes.sameSize') }] : []), ...MEMORY.map((value) => ({ value, label: `${value} MB` }))]} />}
          </FormField>
          <FormField label={t('sandboxes.cpus')}>
            {(field) => <FormSelect id={field.id} value={(!fixedSize && cpu) || (saved ? 'same' : '1')} onValueChange={(value) => setCpu(value === 'same' ? '' : value)} disabled={busy || fixedSize} className="w-full" options={[...(saved ? [{ value: 'same', label: t('sandboxes.sameCpus') }] : []), ...['1', '2', '4'].map((value) => ({ value, label: value }))]} />}
          </FormField>
          <FormField label={t('sandboxes.idle2')} span>
            {(field) => <FormSelect id={field.id} value={idle} onValueChange={setIdle} disabled={busy} className="w-full" options={[{ value: '0', label: t('sandboxes.idle2.0') }, ...IDLE.map((value) => ({ value, label: t(`sandboxes.idle2.${pauses ? 'pause' : 'stop'}${value}` as MessageKey) }))]} />}
          </FormField>
          {volumes.length ? (
            <>
              <FormField label={t('sandboxes.volume')}>
                {(field) => <FormSelect id={field.id} value={volume?.id ?? 'none'} onValueChange={(value) => setVolumeId(value === 'none' ? '' : value)} disabled={busy} className="w-full" options={[{ value: 'none', label: t('sandboxes.volumeNone') }, ...volumes.map((item) => ({ value: item.id, label: item.name }))]} />}
              </FormField>
              {volume ? (
                <FormField label={t('sandboxes.volumeFolder')}>
                  {(field) => <Input {...field} required autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" disabled={busy} value={folder} onChange={(event) => setFolder(event.target.value)} />}
                </FormField>
              ) : null}
            </>
          ) : null}
          <FormField label={t('sandboxes.secrets')} help={t('sandboxes.secretsHelp')} error={wrong.secrets} span>
            {(field) => <Textarea {...field} rows={2} autoComplete="off" spellCheck={false} className="font-mono" placeholder={EXAMPLES.secret} disabled={busy} value={secrets} onChange={(event) => setSecrets(event.target.value)} />}
          </FormField>
          {/* What is saved has its own isolation. */}
          {saved ? null : (
            <fieldset className="flex flex-col gap-4 md:col-span-full">
              <legend className="mb-4 text-sm font-medium text-fg-dim">{t('sandboxes.isolation')}</legend>
              {ISOLATIONS.map((value) => {
                const weak = (least === 'require-microvm' && value !== least) || (!!least && value === '')
                const now = value === '' && best && 'tier' in best && best.node ? t('sandboxes.iso.bestNow', { tier: t(`sandboxes.tier.${best.tier}` as MessageKey), node: best.node }) : ''
                const note = weak ? t('sandboxes.iso.rule') : value === '' ? now : t(value === 'require-microvm' ? 'sandboxes.iso.microvmNote' : 'sandboxes.iso.gvisorNote')
                return <Choice key={value} type="radio" name="isolation" label={t(value === '' ? 'sandboxes.iso.best' : value === 'require-microvm' ? 'sandboxes.iso.microvm' : 'sandboxes.iso.gvisor')} note={note} checked={wanted === value} onChange={() => setIsolation(value)} disabled={busy || weak} />
              })}
            </fieldset>
          )}
        </div>
      </details>
      <p role="status" className={`min-h-6 text-sm ${refused ? 'text-err' : strong ? 'text-fg-dim' : 'text-warn-text'}`}>
        {busy ? t('sandboxes.creating') : where}
        {!busy && place && 'problem' in place && place.noMicrovm ? <> <a href={GUIDE} target="_blank" rel="noreferrer" className="text-brand-text underline">{t('sandboxes.iso.how')}</a></> : null}
      </p>
      {error ? <p ref={show} role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
      {rule ? (
        <div ref={show} role="alert" className="flex flex-col items-start gap-4 rounded-2xl bg-err-wash p-4 text-sm">
          <p className="[overflow-wrap:anywhere]">{t('rule.no', { what: rule.what })} {t(rule.state === 'askable' ? 'rule.askable' : rule.state === 'asked' ? 'rule.asked' : rule.state === 'refused' ? 'rule.refused' : 'rule.change')}</p>
          {rule.state === 'askable' ? <Button type="button" variant="outline" disabled={busy} onClick={() => void submit()}>{t('rule.ask')}</Button> : null}
        </div>
      ) : null}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t('ui.cancel')}</Button>
        <Button type="submit" disabled={busy || !name.trim() || refused || (startsSaved && !saved) || (forAgent && (!agent || can.length > 0 && (!models || !model && !isGood(other))))}>{t(forAgent ? 'sandboxes.goOpen' : 'sandboxes.go2')}</Button>
      </DialogFooter>
    </form>
  )
}
