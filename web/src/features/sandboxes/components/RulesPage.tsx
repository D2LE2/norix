import { useCallback, useState, type FormEvent } from 'react'
import { Navigate } from 'react-router-dom'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import type { SandboxApproval, SandboxLimits, SandboxPolicy } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { relativeAge } from '../../../shared/lib/format'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { FormField } from '../../../shared/ui/Form'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { Options } from '../../outside/components/parts'
import { listProjects } from '../../projects/services/projects-api'
import { wantsText } from '../lib/rules'
import { lines } from '../lib/sandbox'
import { answerApproval, getLimits, listApprovals, listPolicies, setLimits, setPolicy } from '../services/sandboxes-api'
import { Choice, useSend } from './SandboxCopies'
import { SandboxTabs, useRole } from './SandboxTabs'

const EXAMPLES = { templates: 'python\ntools\nimage:ghcr.io/acme/*', addresses: 'pypi.org:443\n*.example.com' }
type Data = { policies: SandboxPolicy[]; approvals: SandboxApproval[]; limits?: SandboxLimits; projects: Project[] }

/** What the sandboxes of the organization can be, and who asks for more (#451). Only for owners. */
export function RulesPage() {
  const { t, apiError } = useLocale()
  const { isOwner } = useRole()
  const [data, setData] = useState<Data | null>(null)
  const [error, setError] = useState('')
  const [answering, setAnswering] = useState('')

  const refresh = useCallback(async () => {
    try {
      const [policies, approvals, limits, projects] = await Promise.all([listPolicies(), listApprovals(), getLimits(), listProjects()])
      setData({ policies, approvals, limits, projects })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, 15_000)
  if (!isOwner) return <Navigate to="/sandboxes" replace />

  async function answer(item: SandboxApproval, approve: boolean) {
    setAnswering(item.id)
    try {
      await answerApproval(item.id, approve)
      toast.success(t(approve ? 'rules.allowed' : 'rules.refused', { person: item.email }))
    } catch (cause) {
      toast.error(apiError(cause))
    }
    await refresh()
    setAnswering('')
  }

  const waiting = data?.approvals.filter((item) => item.state === 'pending') ?? []
  const project = (id: string) => data?.projects.find((item) => item.id === id)?.name ?? ''
  const own = data?.policies.filter((item) => item.projectId).map((item) => project(item.projectId)).filter(Boolean) ?? []
  return (
    <SandboxTabs subtitle={t('rules.subtitle')} requests={data ? waiting.length : undefined}>
      {error ? <ErrorState what={t('sandboxes.tab.rules')} message={error} onRetry={() => void refresh()} /> : null}
      {!data ? (error ? null : <LoadingRows rows={4} columns={2} />) : (
        <>
          {waiting.length ? (
            <LayerCard flush title={t('rules.requests')}>
              <table className="nx-table nx-table--stack">
                <thead>
                  <tr>
                    <th scope="col">{t('rules.who')}</th>
                    <th scope="col">{t('rules.wants')}</th>
                    <th scope="col">{t('rules.when')}</th>
                    <th scope="col"><span className="sr-only">{t('ui.actions')}</span></th>
                  </tr>
                </thead>
                <tbody>
                  {waiting.map((item) => {
                    const at = new Date(Number(item.createdAt) * 1000)
                    return (
                      <tr key={item.id}>
                        <td className="nx-cell-primary">
                          <div className="min-w-0 [overflow-wrap:anywhere]">{item.email}{project(item.projectId) ? <span className="block text-xs font-normal text-fg-dim">{project(item.projectId)}</span> : null}</div>
                        </td>
                        <td data-label={t('rules.wants')}><span className="[overflow-wrap:anywhere]">{wantsText(t, item.wants)}</span></td>
                        <td data-label={t('rules.when')}><time dateTime={at.toISOString()} title={at.toLocaleString()}>{relativeAge(t, at.toISOString())}</time></td>
                        <td className="nx-cell-actions">
                          <div className="flex justify-end gap-2">
                            <Button type="button" size="sm" variant="outline" disabled={!!answering} aria-label={t('rules.allowNamed', { person: item.email })} onClick={() => void answer(item, true)}>{t('rules.allow')}</Button>
                            <Button type="button" size="sm" variant="ghost" className="text-err" disabled={!!answering} aria-label={t('rules.refuseNamed', { person: item.email })} onClick={() => void answer(item, false)}>{t('rules.refuse')}</Button>
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </LayerCard>
          ) : null}
          <PolicyForm policy={data.policies.find((item) => !item.projectId)} own={own} onSaved={refresh} />
          <LimitsForm limits={data.limits} onSaved={refresh} />
        </>
      )}
    </SandboxTabs>
  )
}

/** The rules of all the projects. The ones of one project are written with the CLI. */
function PolicyForm({ policy, own, onSaved }: { policy?: SandboxPolicy; own: string[]; onSaved: () => Promise<void> }) {
  const { t } = useLocale()
  const { busy, error, send, done } = useSend()
  const [isolation, setIsolation] = useState(policy?.isolation ?? '')
  const [only, setOnly] = useState(policy?.templates.length ? 'some' : 'any')
  const [templates, setTemplates] = useState(policy?.templates.join('\n') ?? '')
  const [internet, setInternet] = useState(policy?.egressMode || 'open')
  const [addresses, setAddresses] = useState(policy?.egressAllow.join('\n') ?? '')
  const [approvals, setApprovals] = useState(policy?.approvals ?? false)
  const [wrong, setWrong] = useState(false)

  function submit(event: FormEvent) {
    event.preventDefault()
    const names = only === 'some' ? lines(templates) : []
    setWrong(only === 'some' && !names.length)
    if (only === 'some' && !names.length) return
    void send(async () => {
      await setPolicy({ isolation, templates: names, egressMode: internet, egressAllow: internet === 'restricted' ? lines(addresses) : [], approvals })
      toast.success(t('rules.saved'))
      await onSaved()
      done()
    })
  }
  return (
    <LayerCard title={t('sandboxes.tab.rules')} description={t('rules.hint')}>
      <form className="flex max-w-2xl flex-col gap-6" onSubmit={submit}>
        {own.length ? <p className="text-sm text-fg-dim [overflow-wrap:anywhere]">{t(own.length === 1 ? 'rules.own1' : 'rules.own', { names: own.join(', ') })}</p> : null}
        <Options name="isolation" title={t('rules.isolation')} value={isolation} onChange={setIsolation} disabled={busy} options={[{ value: '', label: t('rules.isolation.any') }, { value: 'require-gvisor', label: t('sandboxes.iso.gvisor') }, { value: 'require-microvm', label: t('sandboxes.iso.microvm') }]} />
        <Options name="templates" title={t('rules.templates')} value={only} onChange={setOnly} disabled={busy} options={[{ value: 'any', label: t('rules.templates.any') }, { value: 'some', label: t('rules.templates.some') }]} />
        {only === 'some' ? (
          <FormField label={t('rules.templates.list')} help={t('rules.templates.help')} error={wrong ? t('rules.templates.empty') : undefined}>
            {(field) => <Textarea {...field} rows={3} spellCheck={false} className="font-mono" placeholder={EXAMPLES.templates} disabled={busy} value={templates} onChange={(event) => setTemplates(event.target.value)} />}
          </FormField>
        ) : null}
        <Options name="most" title={t('rules.internet')} value={internet} onChange={setInternet} disabled={busy} options={[{ value: 'deny', label: t('sandboxes.net.none') }, { value: 'restricted', label: t('sandboxes.net.some') }, { value: 'open', label: t('sandboxes.net.all') }]} />
        {internet === 'restricted' ? (
          <FormField label={t('sandboxes.net.addresses')} help={t('rules.internet.help')}>
            {(field) => <Textarea {...field} rows={3} spellCheck={false} className="font-mono" placeholder={EXAMPLES.addresses} disabled={busy} value={addresses} onChange={(event) => setAddresses(event.target.value)} />}
          </FormField>
        ) : null}
        <Choice label={t('rules.approvals')} checked={approvals} onChange={setApprovals} disabled={busy} />
        {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
        <Button type="submit" className="self-start" disabled={busy}>{t('rules.save')}</Button>
      </form>
    </LayerCard>
  )
}

/** Its numbers are the ones that the CLI can change. */
function LimitsForm({ limits, onSaved }: { limits?: SandboxLimits; onSaved: () => Promise<void> }) {
  const { t } = useLocale()
  const { busy, error, send, done } = useSend()
  const now = limits?.mode || 'watch'
  const [mode, setMode] = useState(now)
  function submit(event: FormEvent) {
    event.preventDefault()
    void send(async () => {
      await setLimits({ mode, connections: limits?.connections, mbit: limits?.mbit, destinations: limits?.destinations })
      toast.success(t('rules.saved'))
      await onSaved()
      done()
    })
  }
  return (
    <LayerCard title={t('rules.abuse')} description={t('rules.abuseHint')}>
      <form className="flex max-w-2xl flex-col gap-6" onSubmit={submit}>
        <Options name="abuse" title={t('rules.abuseDo')} value={mode} onChange={setMode} disabled={busy} options={['watch', 'limit', 'stop'].map((value) => ({ value, label: t(`rules.abuse.${value}` as MessageKey) }))} />
        {error ? <p role="alert" className="text-sm text-err [overflow-wrap:anywhere]">{error}</p> : null}
        <Button type="submit" variant="outline" className="self-start" disabled={busy || mode === now}>{t('rules.save')}</Button>
      </form>
    </LayerCard>
  )
}
